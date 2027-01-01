package dev.patchpilot.ui

import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.toComposeImageBitmap
import org.jetbrains.skia.Image

internal actual fun decodeImage(file: String): ImageBitmap? =
    readFile(file)?.let { runCatching { Image.makeFromEncoded(it).toComposeImageBitmap() }.getOrNull() }

private fun readFile(path: String): ByteArray? = java.io.File(path).takeIf { it.isFile }?.readBytes()
