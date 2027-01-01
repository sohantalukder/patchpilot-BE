package dev.patchpilot.monitor

/** A box painted over a screenshot, in image pixels. [kind] is one of monitor-v1's mask kinds. */
public class MonitorMask(public val x: Int, public val y: Int, public val w: Int, public val h: Int, public val kind: String)

/** A masked screenshot: a JPEG at most 1,280 pixels on its longer side, and the boxes painted over it. */
public class MonitorScreenshot(public val jpeg: ByteArray, public val width: Int, public val height: Int, public val masks: List<MonitorMask>)

/** Platform glue that captures and masks the screen, at most [maxSide] pixels on its longer side. Null when there is nothing safe to send. */
public fun interface ScreenCapture {
    public fun capture(maxSide: Int): MonitorScreenshot?

    /** The view tree now (monitor-v1 "Error", `viewHierarchy`, since S6), or null when the platform can't read it. */
    public fun viewHierarchy(): Map<String, Any?>? = null
}

internal object Screenshots {
    const val MAX_SIDE = 1_280
    const val MAX_BYTES = 1 shl 20
    private val KINDS = setOf("text", "image", "input", "secure", "web", "video", "custom", "window")

    /** The record's `screenshot` member, or null when the image breaks a limit. Masks are clipped to the image. */
    fun member(id: String, s: MonitorScreenshot): Map<String, Any?>? {
        if (s.width !in 1..MAX_SIDE || s.height !in 1..MAX_SIDE || s.jpeg.size > MAX_BYTES || s.jpeg.isEmpty()) return null
        val masks = s.masks.filter { it.kind in KINDS }.mapNotNull { m ->
            val x = m.x.coerceIn(0, s.width)
            val y = m.y.coerceIn(0, s.height)
            val w = minOf(m.x + m.w, s.width) - x
            val h = minOf(m.y + m.h, s.height) - y
            if (w < 1 || h < 1) null else linkedMapOf("x" to x.toLong(), "y" to y.toLong(), "w" to w.toLong(), "h" to h.toLong(), "kind" to m.kind)
        }.take(256)
        return linkedMapOf("id" to id, "width" to s.width.toLong(), "height" to s.height.toLong(), "masks" to masks)
    }
}
