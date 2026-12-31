package dev.patchpilot.monitor

import java.io.ByteArrayOutputStream

/** A frame for an error, taken [msBefore] milliseconds before it. */
public class CapturedFrame(public val msBefore: Long, public val image: MonitorScreenshot)

/**
 * The frames of the last 30 seconds (monitor-v1, "Frames"), in memory only: at most one a tick, a frame identical to
 * the one before it is skipped, at most [MAX] kept.
 */
internal class FrameRing(private val clock: () -> Long) {
    private val frames = ArrayDeque<Pair<Long, MonitorScreenshot>>()

    @Synchronized
    fun add(f: MonitorScreenshot) {
        val now = clock()
        if (frames.lastOrNull()?.second?.jpeg?.contentEquals(f.jpeg) == true) return
        frames.addLast(now to f)
        trim(now)
    }

    /** The frames of the last 30 seconds, oldest first; the ring is emptied. */
    @Synchronized
    fun take(): List<CapturedFrame> {
        val now = clock()
        trim(now)
        return frames.map { CapturedFrame(now - it.first, it.second) }.also { frames.clear() }
    }

    @Synchronized
    fun clear() = frames.clear()

    private fun trim(now: Long) {
        while (frames.isNotEmpty() && (now - frames.first().first > WINDOW_MS || frames.size > MAX)) frames.removeFirst()
    }

    companion object {
        const val MAX = 30
        const val WINDOW_MS = 30_000L
        const val MAX_SIDE = 480
        const val MAX_BYTES = 2 shl 20

        /**
         * The record's `frames` member and the bundle to upload, or null with nothing to send. Frames break no limit:
         * a frame over the size, one older than 30 seconds, or one at the same time as the frame after it is left out,
         * and the oldest go until the bundle fits.
         */
        fun member(id: String, given: List<CapturedFrame>): Pair<Map<String, Any?>, ByteArray>? {
            var list = given.filter { it.msBefore in 0..WINDOW_MS && it.image.width in 1..MAX_SIDE && it.image.height in 1..MAX_SIDE && it.image.jpeg.isNotEmpty() }
                .sortedByDescending { it.msBefore }.distinctBy { it.msBefore }.takeLast(MAX)
            while (list.isNotEmpty() && list.sumOf { 4 + it.image.jpeg.size } > MAX_BYTES) list = list.drop(1)
            if (list.isEmpty()) return null
            val items = list.map { linkedMapOf("t" to it.msBefore, "width" to it.image.width.toLong(), "height" to it.image.height.toLong()) }
            val out = ByteArrayOutputStream()
            for (f in list) {
                val n = f.image.jpeg.size
                out.write(byteArrayOf((n ushr 24).toByte(), (n ushr 16).toByte(), (n ushr 8).toByte(), n.toByte()))
                out.write(f.image.jpeg)
            }
            return linkedMapOf("id" to id, "items" to items) to out.toByteArray()
        }
    }
}
