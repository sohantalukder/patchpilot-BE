package dev.patchpilot.ui

import android.graphics.BitmapFactory
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap

internal actual fun decodeImage(file: String): ImageBitmap? = BitmapFactory.decodeFile(file)?.asImageBitmap()
