package dev.patchpilot.ui

import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.toComposeImageBitmap
import kotlinx.cinterop.addressOf
import kotlinx.cinterop.usePinned
import org.jetbrains.skia.Image
import platform.Foundation.NSData
import platform.Foundation.dataWithContentsOfFile

internal actual fun decodeImage(file: String): ImageBitmap? =
    readFile(file)?.let { runCatching { Image.makeFromEncoded(it).toComposeImageBitmap() }.getOrNull() }

@OptIn(kotlinx.cinterop.ExperimentalForeignApi::class)
private fun readFile(path: String): ByteArray? {
    val data = NSData.dataWithContentsOfFile(path) ?: return null
    val n = data.length.toInt()
    if (n == 0) return ByteArray(0)
    val out = ByteArray(n)
    out.usePinned { platform.posix.memcpy(it.addressOf(0), data.bytes, data.length) }
    return out
}
