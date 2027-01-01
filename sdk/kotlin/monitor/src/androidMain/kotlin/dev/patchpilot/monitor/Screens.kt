package dev.patchpilot.monitor

import android.app.Activity
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.Rect
import android.os.Build
import android.os.Handler
import android.os.HandlerThread
import android.os.Looper
import android.text.InputType
import android.text.method.PasswordTransformationMethod
import android.view.PixelCopy
import android.view.SurfaceView
import android.view.TextureView
import android.view.View
import android.view.ViewGroup
import android.view.WindowManager
import android.webkit.WebView
import android.widget.EditText
import android.widget.ImageView
import android.widget.TextView
import java.io.ByteArrayOutputStream
import java.lang.ref.WeakReference
import java.util.Collections
import java.util.WeakHashMap
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger

/**
 * Masks [view] whole in screenshots, whatever it draws: a custom-drawn chart, a card number in a canvas.
 */
public fun PatchPilotMonitor.mask(view: View) {
    AndroidScreens.overrides[view] = true
}

/**
 * Lifts the default masking of text, inputs and images for [view] and what it contains. Secure inputs, web views,
 * video and camera surfaces stay masked.
 */
public fun PatchPilotMonitor.unmask(view: View) {
    AndroidScreens.overrides[view] = false
}

/** For wrappers that start after the first activity resumed (React Native): the activity on screen now. */
public fun PatchPilotMonitor.setActivity(activity: Activity) = AndroidScreens.resumed(activity)

/**
 * Turns an image a wrapper captured and masked itself (Flutter's PNG) into the core's form: a JPEG at most 1,280
 * pixels on its longer side, with its masks scaled to match. Null when the bytes aren't an image.
 */
@JvmOverloads
public fun PatchPilotMonitor.screenshotOf(image: ByteArray, masks: List<MonitorMask>, maxSide: Int = 1_280): MonitorScreenshot? {
    val bitmap = BitmapFactory.decodeByteArray(image, 0, image.size) ?: return null
    return AndroidScreens.encode(bitmap, masks, maxSide)
}

/**
 * Native screen capture (monitor-v1, "Screenshots"): the resumed activity's window read with PixelCopy (Android 8
 * and later), its masks found from the view tree before and after the copy. Different masks, a failed copy or a
 * wait past [WAIT_MS] give no screenshot.
 */
internal object AndroidScreens : ScreenCapture {
    private const val WAIT_MS = 500L
    private val MASK_COLOR = Color.rgb(0x2B, 0x30, 0x36)

    val overrides: MutableMap<View, Boolean> = Collections.synchronizedMap(WeakHashMap())

    @Volatile private var resumed: WeakReference<Activity>? = null

    fun resumed(activity: Activity) {
        resumed = WeakReference(activity)
    }

    fun paused(activity: Activity) {
        if (resumed?.get() === activity) resumed = null
    }

    private val main = Handler(Looper.getMainLooper())
    private val copies by lazy { Handler(HandlerThread("patchpilot-monitor-capture").apply { start() }.looper) }

    override fun capture(maxSide: Int): MonitorScreenshot? {
        if (Build.VERSION.SDK_INT < 26) return null
        val activity = resumed?.get() ?: return null
        val window = activity.window ?: return null
        val root = window.decorView
        val before = onMain { if (root.width > 0 && root.height > 0) masks(root) else null } ?: return null
        val w = root.width
        val h = root.height
        val bitmap = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888)
        if (window.attributes.flags and WindowManager.LayoutParams.FLAG_SECURE != 0) {
            return encode(bitmap, listOf(MonitorMask(0, 0, w, h, "window")), maxSide)
        }
        val result = AtomicInteger(-1)
        val done = CountDownLatch(1)
        try {
            PixelCopy.request(window, bitmap, { r -> result.set(r); done.countDown() }, copies)
        } catch (e: IllegalArgumentException) {
            return null
        }
        if (!done.await(WAIT_MS, TimeUnit.MILLISECONDS) || result.get() != PixelCopy.SUCCESS) return null
        val after = onMain { if (root.width == w && root.height == h) masks(root) else null } ?: return null
        if (!same(before, after)) return null
        return encode(bitmap, before, maxSide)
    }

    /**
     * Paints [masks] over [bitmap], scales it to at most [maxSide] pixels on its longer side and encodes it as JPEG:
     * quality 70 for a screenshot, 50 for a frame.
     */
    fun encode(bitmap: Bitmap, masks: List<MonitorMask>, maxSide: Int): MonitorScreenshot? {
        val mutable = if (bitmap.isMutable) bitmap else bitmap.copy(Bitmap.Config.ARGB_8888, true) ?: return null
        val canvas = Canvas(mutable)
        val paint = Paint().apply { color = MASK_COLOR }
        for (m in masks) canvas.drawRect(Rect(m.x, m.y, m.x + m.w, m.y + m.h), paint)
        val scale = minOf(1f, maxSide.toFloat() / maxOf(mutable.width, mutable.height))
        val w = maxOf(1, (mutable.width * scale).toInt())
        val h = maxOf(1, (mutable.height * scale).toInt())
        val out = if (scale < 1f) Bitmap.createScaledBitmap(mutable, w, h, true) else mutable
        val jpeg = ByteArrayOutputStream().also { out.compress(Bitmap.CompressFormat.JPEG, if (maxSide <= FrameRing.MAX_SIDE) 50 else 70, it) }.toByteArray()
        val scaled = masks.map { MonitorMask((it.x * scale).toInt(), (it.y * scale).toInt(), maxOf(1, (it.w * scale).toInt()), maxOf(1, (it.h * scale).toInt()), it.kind) }
        return MonitorScreenshot(jpeg, w, h, scaled)
    }

    /** Runs [block] on the main thread, waiting at most [WAIT_MS]; null when it took longer or failed. */
    private fun <T> onMain(block: () -> T?): T? {
        if (Looper.myLooper() == Looper.getMainLooper()) return runCatching(block).getOrNull()
        var out: T? = null
        val done = CountDownLatch(1)
        main.post {
            out = runCatching(block).getOrNull()
            done.countDown()
        }
        return if (done.await(WAIT_MS, TimeUnit.MILLISECONDS)) out else null
    }

    private fun same(a: List<MonitorMask>, b: List<MonitorMask>) =
        a.size == b.size && a.indices.all { a[it].x == b[it].x && a[it].y == b[it].y && a[it].w == b[it].w && a[it].h == b[it].h && a[it].kind == b[it].kind }

    /** The boxes to paint over, in window pixels, from the view tree under [root]. Main thread only. */
    fun masks(root: View): List<MonitorMask> {
        val out = ArrayList<MonitorMask>()
        walk(root, false, out, IntArray(2), Rect(0, 0, root.width, root.height))
        return out
    }

    private fun walk(v: View, unmasked: Boolean, out: MutableList<MonitorMask>, loc: IntArray, bounds: Rect) {
        if (v.visibility != View.VISIBLE || v.width == 0 || v.height == 0 || v.alpha == 0f) return
        val override = overrides[v]
        val kind = if (override == true) "custom" else kindOf(v)
        val always = kind == "custom" || kind in ALWAYS
        if (kind != null && (always || !(unmasked || override == false))) {
            v.getLocationInWindow(loc)
            val r = Rect(loc[0], loc[1], loc[0] + v.width, loc[1] + v.height)
            if (r.intersect(bounds)) out.add(MonitorMask(r.left, r.top, r.width(), r.height(), kind))
            return
        }
        if (v is ViewGroup) for (i in 0 until v.childCount) walk(v.getChildAt(i), unmasked || override == false, out, loc, bounds)
    }

    private val ALWAYS = setOf("secure", "web", "video")

    /**
     * The resumed window's view tree (monitor-v1 "Error", `viewHierarchy`, since S6): each view's class, resource name,
     * frame in density-independent points and visibility, at most [MAX_VIEWS] views and [MAX_DEPTH] levels, never text.
     */
    override fun viewHierarchy(): Map<String, Any?>? {
        val activity = resumed?.get() ?: return null
        return onMain {
            val root = activity.window?.decorView ?: return@onMain null
            val density = root.resources.displayMetrics.density.takeIf { it > 0f } ?: 1f
            val count = intArrayOf(0)
            node(root, 1, density, count, IntArray(2))
        }
    }

    private fun node(v: View, depth: Int, density: Float, count: IntArray, loc: IntArray): Map<String, Any?>? {
        if (count[0] >= MAX_VIEWS) return null
        count[0]++
        v.getLocationInWindow(loc)
        val m = linkedMapOf<String, Any?>("class" to v.javaClass.simpleName.ifEmpty { v.javaClass.name })
        if (v.id != View.NO_ID) runCatching { v.resources.getResourceEntryName(v.id) }.getOrNull()?.let { m["identifier"] = it }
        m["x"] = loc[0] / density
        m["y"] = loc[1] / density
        m["width"] = v.width / density
        m["height"] = v.height / density
        m["visible"] = v.visibility == View.VISIBLE
        if (v is ViewGroup && depth < MAX_DEPTH) {
            val children = (0 until v.childCount).mapNotNull { node(v.getChildAt(it), depth + 1, density, count, loc) }
            if (children.isNotEmpty()) m["children"] = children
        }
        return m
    }

    private const val MAX_VIEWS = 1_000
    private const val MAX_DEPTH = 30

    /** React Native's newer text view is a ViewGroup, not a TextView. */
    private const val RN_TEXT = "com.facebook.react.views.text.PreparedLayoutTextView"

    private fun kindOf(v: View): String? = when {
        v is WebView -> "web"
        v is SurfaceView || v is TextureView -> "video"
        v is EditText -> if (secure(v)) "secure" else "input"
        v is TextView -> if (secure(v)) "secure" else "text"
        v is ImageView -> "image"
        v.javaClass.name == RN_TEXT -> "text"
        else -> null
    }

    private fun secure(v: TextView): Boolean {
        val variation = v.inputType and (InputType.TYPE_MASK_CLASS or InputType.TYPE_MASK_VARIATION)
        return v.transformationMethod is PasswordTransformationMethod || variation in setOf(
            InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD,
            InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD,
            InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_WEB_PASSWORD,
            InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_VARIATION_PASSWORD,
        )
    }
}
