package dev.patchpilot.monitor

import android.app.Activity
import android.os.Build
import android.os.Handler
import android.os.HandlerThread
import android.os.Looper
import android.os.Process
import android.os.SystemClock
import android.view.FrameMetrics
import android.view.ViewTreeObserver
import android.view.Window
import java.util.WeakHashMap

/**
 * Mobile vitals on Android (ADR-0050): the cold start from the process start to the first activity's first draw, a
 * warm start from an activity created with none left to its first draw, and the frames each resumed window draws,
 * counted with FrameMetrics (Android 7 and later): slow over 1.5 frame intervals, frozen over 700 ms.
 */
internal class AndroidVitals(private val countFrames: Boolean, private val coldCandidate: Boolean) {
    private val main = Handler(Looper.getMainLooper())
    private val metrics by lazy { Handler(HandlerThread("patchpilot-monitor-frames").apply { start() }.looper) }
    private val listeners = WeakHashMap<Window, Window.OnFrameMetricsAvailableListener>()
    private var live = 0
    private var first = true

    fun created(activity: Activity) {
        val none = live++ == 0
        val isFirst = first
        first = false
        if (!none) return
        val cold = isFirst && coldCandidate && Build.VERSION.SDK_INT >= 24
        if (!isFirst || cold) {
            val start = if (cold) processStartMs() else System.currentTimeMillis()
            firstDraw(activity) { PatchPilotMonitor.recordAppStart(cold, start, System.currentTimeMillis() - start) }
        }
    }

    fun destroyed() {
        live = maxOf(0, live - 1)
    }

    fun resumed(activity: Activity) {
        if (!countFrames || Build.VERSION.SDK_INT < 24) return
        val window = activity.window ?: return
        @Suppress("DEPRECATION")
        val rate = activity.windowManager.defaultDisplay.refreshRate.takeIf { it >= 1f } ?: 60f
        val slowNs = (1.5 * 1_000_000_000 / rate).toLong()
        val listener = Window.OnFrameMetricsAvailableListener { _, m, _ ->
            val ns = m.getMetric(FrameMetrics.TOTAL_DURATION)
            PatchPilotMonitor.recordFrames(1, if (ns > slowNs) 1 else 0, if (ns > FROZEN_NS) 1 else 0)
        }
        runCatching { window.addOnFrameMetricsAvailableListener(listener, metrics) }.onSuccess { listeners[window] = listener }
    }

    fun paused(activity: Activity) {
        if (Build.VERSION.SDK_INT < 24) return
        val window = activity.window ?: return
        listeners.remove(window)?.let { runCatching { window.removeOnFrameMetricsAvailableListener(it) } }
    }

    /** Runs [done] on the main thread right after [activity]'s window first draws. */
    private fun firstDraw(activity: Activity, done: () -> Unit) {
        val view = activity.window?.decorView ?: return
        val listener = object : ViewTreeObserver.OnDrawListener {
            var fired = false
            override fun onDraw() {
                if (fired) return
                fired = true
                main.post {
                    done()
                    view.viewTreeObserver.takeIf { it.isAlive }?.removeOnDrawListener(this)
                }
            }
        }
        view.viewTreeObserver.addOnDrawListener(listener)
    }

    private companion object {
        const val FROZEN_NS = 700_000_000L

        /** When the process started, in milliseconds since the epoch (Android 7 and later). */
        fun processStartMs(): Long = System.currentTimeMillis() - (SystemClock.uptimeMillis() - Process.getStartUptimeMillis())
    }
}
