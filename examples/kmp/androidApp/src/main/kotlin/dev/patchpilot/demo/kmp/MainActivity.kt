package dev.patchpilot.demo.kmp

import android.graphics.BitmapFactory
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import dev.patchpilot.data.PatchPilotData
import dev.patchpilot.data.create
import dev.patchpilot.demo.shared.DemoData
import kotlinx.coroutines.launch
import java.io.File

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        val demo = shared ?: DemoData(PatchPilotData.create(this)).also { shared = it }
        setContent { MaterialTheme { Surface { DemoScreen(demo) } } }
    }

    companion object {
        /** One SDK instance per process, as the SDK README asks. */
        private var shared: DemoData? = null
    }
}

@Composable
fun DemoScreen(demo: DemoData) {
    var state by remember { mutableStateOf(demo.state()) }
    var status by remember { mutableStateOf("Not refreshed yet") }
    val scope = rememberCoroutineScope()
    val bannerColor = runCatching { Color(android.graphics.Color.parseColor(state.bannerColor)) }.getOrDefault(Color.Gray)
    val promo = state.promoPath?.let { BitmapFactory.decodeFile(it) }

    Column(
        Modifier.fillMaxSize().safeDrawingPadding().verticalScroll(rememberScrollState()).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(state.title, style = MaterialTheme.typography.headlineMedium)
        Text("Revision: ${state.revision}", style = MaterialTheme.typography.bodySmall)
        if (state.bannerEnabled) {
            Text(
                "Banner ${state.bannerColor}",
                color = if (bannerColor.luminance() > 0.4f) Color.Black else Color.White,
                style = MaterialTheme.typography.titleMedium,
                modifier = Modifier.fillMaxWidth().background(bannerColor, RoundedCornerShape(8.dp)).padding(16.dp),
            )
        } else {
            Text("Banner off", style = MaterialTheme.typography.titleMedium)
        }
        Text("Items: ${state.maxItems}   Ratio: ${state.ratio}")
        Text("Theme: ${state.theme}", fontFamily = FontFamily.Monospace)
        Text("Checkout v2: ${state.checkout}", style = MaterialTheme.typography.titleMedium)
        if (promo != null) {
            Image(promo.asImageBitmap(), contentDescription = "Promo image", modifier = Modifier.fillMaxWidth(), contentScale = ContentScale.FillWidth)
        } else {
            Text("No promo image")
        }
        Text("Catalog: ${state.catalogPath?.let { File(it).readText() } ?: "none"}", fontFamily = FontFamily.Monospace)
        Text("Last refresh: $status", style = MaterialTheme.typography.bodySmall)
        Button(onClick = {
            status = "refreshing…"
            scope.launch {
                status = demo.refresh()
                state = demo.state()
            }
        }, modifier = Modifier.fillMaxWidth()) { Text("Refresh") }
    }
}
