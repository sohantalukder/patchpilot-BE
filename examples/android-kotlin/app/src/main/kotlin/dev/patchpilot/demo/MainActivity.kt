package dev.patchpilot.demo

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
import androidx.compose.runtime.collectAsState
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
import kotlinx.coroutines.launch
import java.io.File

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        val data = sdk ?: PatchPilotData.create(this).also { sdk = it }
        setContent { MaterialTheme { Surface { DemoScreen(data) } } }
    }

    companion object {
        /** One SDK instance per process, as the SDK README asks. */
        private var sdk: PatchPilotData? = null
    }
}

@Composable
fun DemoScreen(data: PatchPilotData) {
    val snapshot by data.changes.collectAsState()
    var status by remember { mutableStateOf("Not refreshed yet") }
    val scope = rememberCoroutineScope()
    val bannerColor = runCatching { Color(android.graphics.Color.parseColor(data.string("banner.color", "#9E9E9E"))) }
        .getOrDefault(Color.Gray)
    val checkout = data.flag("checkout.v2")
    val promo = data.resource("img/promo.png")?.let { BitmapFactory.decodeFile(it) }
    val catalog = data.resource("catalog.json")?.let { File(it).readText() }

    Column(
        Modifier.fillMaxSize().safeDrawingPadding().verticalScroll(rememberScrollState()).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(data.string("home.title", "Welcome"), style = MaterialTheme.typography.headlineMedium)
        Text("Revision: ${snapshot.revisionId ?: "embedded defaults"}", style = MaterialTheme.typography.bodySmall)
        if (data.bool("banner.enabled", false)) {
            Text(
                "Banner ${data.string("banner.color", "")}",
                color = if (bannerColor.luminance() > 0.4f) Color.Black else Color.White,
                style = MaterialTheme.typography.titleMedium,
                modifier = Modifier.fillMaxWidth().background(bannerColor, RoundedCornerShape(8.dp)).padding(16.dp),
            )
        } else {
            Text("Banner off", style = MaterialTheme.typography.titleMedium)
        }
        Text("Items: ${data.int("maxItems", 0)}   Ratio: ${data.double("ratio", 0.0)}")
        Text("Theme: ${data.json("theme") ?: "none"}", fontFamily = FontFamily.Monospace)
        Text(
            "Checkout v2: " + (checkout?.let { "variant ${it.variant}" } ?: "no flag (defaults)"),
            style = MaterialTheme.typography.titleMedium,
        )
        if (promo != null) {
            Image(promo.asImageBitmap(), contentDescription = "Promo image", modifier = Modifier.fillMaxWidth(), contentScale = ContentScale.FillWidth)
        } else {
            Text("No promo image")
        }
        Text("Catalog: ${catalog ?: "none"}", fontFamily = FontFamily.Monospace)
        Text("Last refresh: $status", style = MaterialTheme.typography.bodySmall)
        Button(onClick = {
            status = "refreshing…"
            scope.launch {
                val r = data.refresh()
                status = listOfNotNull(r.status, r.error).joinToString(" ")
            }
        }, modifier = Modifier.fillMaxWidth()) { Text("Refresh") }
    }
}
