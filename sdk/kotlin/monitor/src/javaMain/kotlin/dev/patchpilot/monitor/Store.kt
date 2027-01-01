package dev.patchpilot.monitor

import java.io.File
import java.io.FileOutputStream
import java.security.SecureRandom
import java.util.Base64
import java.util.TreeMap
import java.util.zip.CRC32

/** Files in the core's directory (monitor-v1, "Storage"), each written whole and renamed into place. */
internal class Store(private val dir: File) {
    private val queueDir = File(dir, "queue")
    private val timelineFile = File(dir, "timeline")
    private val attachDir = File(dir, "attachments")

    /** Queue file name to its size, oldest first: `<time>-<sequence>-<id>-<kind initial>.json`. */
    private val queue = TreeMap<String, Long>()
    private var sequence = 0
    var queueBytes = 0L
        private set
    val queueCount get() = queue.size

    init {
        queueDir.mkdirs()
        queueDir.listFiles()?.forEach { f ->
            if (f.name.endsWith(".tmp")) f.delete() else queue[f.name] = f.length().also { queueBytes += it }
        }
    }

    @Suppress("UNCHECKED_CAST")
    fun readJson(name: String): MutableMap<String, Any?>? = try {
        File(dir, name).takeIf { it.isFile }?.let { LinkedHashMap(Json.parse(it.readText()) as Map<String, Any?>) }
    } catch (e: Exception) {
        null
    }

    fun writeJson(name: String, value: Map<String, Any?>) = atomic(File(dir, name), Json.write(value).toByteArray())

    fun delete(name: String) {
        File(dir, name).delete()
    }

    private fun atomic(f: File, bytes: ByteArray) {
        val tmp = File(f.parentFile, f.name + ".tmp")
        FileOutputStream(tmp).use {
            it.write(bytes)
            it.fd.sync()
        }
        if (!tmp.renameTo(f)) {
            f.delete()
            tmp.renameTo(f)
        }
    }

    /**
     * Adds a queue entry, first evicting to stay within the count and byte limits: the oldest log, else the oldest
     * record. Returns how many were evicted.
     */
    fun enqueue(time: Long, id: String, kind: String, entry: Map<String, Any?>): Int {
        val bytes = Json.write(entry).toByteArray()
        var evicted = 0
        while (queue.isNotEmpty() && (queue.size >= MAX_QUEUE || queueBytes + bytes.size > MAX_QUEUE_BYTES)) {
            remove(queue.keys.firstOrNull { it.endsWith("-l.json") } ?: queue.firstKey())
            evicted++
        }
        // The sequence keeps arrival order within a millisecond; it restarts with the process, which only reorders
        // records written in the same millisecond as a restart.
        val name = "%013d-%06d-%s-%s.json".format(time, sequence++ % 1_000_000, id, kind.take(1))
        atomic(File(queueDir, name), bytes)
        queue[name] = bytes.size.toLong()
        queueBytes += bytes.size
        return evicted
    }

    fun queueNames(): List<String> = queue.keys.toList()

    @Suppress("UNCHECKED_CAST")
    fun readEntry(name: String): Map<String, Any?>? = try {
        Json.parse(File(queueDir, name).readText()) as Map<String, Any?>
    } catch (e: Exception) {
        null
    }

    fun remove(name: String) {
        queue.remove(name)?.let { queueBytes -= it }
        File(queueDir, name).delete()
    }

    fun clearQueue(): Int {
        val n = queue.size
        queue.keys.toList().forEach { remove(it) }
        return n
    }

    /**
     * Keeps a screenshot (`ext` "jpg"), frames bundle ("frames"), OS report ("anr", "tombstone") or app file ("file") as `<time>-<id>-<recordId>.<ext>`, at most
     * [MAX_ATTACHMENTS] of both: a new one replaces the oldest.
     */
    fun addAttachment(time: Long, id: String, recordId: String, bytes: ByteArray, ext: String = "jpg") {
        attachDir.mkdirs()
        attachmentNames().dropLast(MAX_ATTACHMENTS - 1).forEach { removeAttachment(it) }
        atomic(File(attachDir, "%013d-%s-%s.%s".format(time, id, recordId, ext)), bytes)
    }

    /** Waiting screenshots, frame bundles and OS reports, oldest first. */
    fun attachmentNames(): List<String> =
        attachDir.listFiles()?.map { it.name }?.filter { it.substringAfterLast('.') in ATTACHMENT_EXTS }?.sorted().orEmpty()

    fun readAttachment(name: String): ByteArray? = try {
        File(attachDir, name).readBytes()
    } catch (e: Exception) {
        null
    }

    fun removeAttachment(name: String) {
        File(attachDir, name).delete()
    }

    fun clearAttachments() = attachDir.listFiles()?.forEach { it.delete() }

    /** Appends timeline lines, each `<crc32 hex> <json>`. */
    fun appendTimeline(lines: List<String>) {
        if (lines.isEmpty()) return
        FileOutputStream(timelineFile, true).use { out ->
            out.write(lines.joinToString("") { line(it) }.toByteArray())
        }
    }

    fun rewriteTimeline(lines: List<String>) = atomic(timelineFile, lines.joinToString("") { line(it) }.toByteArray())

    fun clearTimeline() {
        timelineFile.delete()
    }

    private fun line(json: String) = "%08x %s\n".format(crc(json), json)

    private fun crc(s: String) = CRC32().also { it.update(s.toByteArray()) }.value

    /** The timeline's valid lines in order; a line whose checksum doesn't match is skipped. */
    fun readTimeline(): List<String> = try {
        timelineFile.takeIf { it.isFile }?.readLines().orEmpty().mapNotNull { l ->
            val json = l.substringAfter(' ', "")
            l.substringBefore(' ').toLongOrNull(16)?.takeIf { it == crc(json) }?.let { json }
        }
    } catch (e: Exception) {
        emptyList()
    }

    companion object {
        const val MAX_QUEUE = 1_000
        const val MAX_QUEUE_BYTES = 4L shl 20
        const val MAX_ATTACHMENTS = 5
        val ATTACHMENT_EXTS = setOf("jpg", "frames", "anr", "tombstone", "file", "replay")
        private val random = SecureRandom()

        fun randomBytes(n: Int) = ByteArray(n).also { random.nextBytes(it) }

        fun installationId(): String = Base64.getUrlEncoder().withoutPadding().encodeToString(randomBytes(16))

        /** A UUIDv7: 48 bits of Unix milliseconds, version 7, variant 10, random rest. */
        fun uuid7(nowMs: Long): String {
            val b = randomBytes(16)
            for (i in 0 until 6) b[i] = (nowMs ushr (8 * (5 - i))).toByte()
            b[6] = (0x70 or (b[6].toInt() and 0x0f)).toByte()
            b[8] = (0x80 or (b[8].toInt() and 0x3f)).toByte()
            val h = b.joinToString("") { "%02x".format(it) }
            return "${h.substring(0, 8)}-${h.substring(8, 12)}-${h.substring(12, 16)}-${h.substring(16, 20)}-${h.substring(20)}"
        }
    }
}
