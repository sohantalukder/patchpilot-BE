package dev.patchpilot.demo.kmp

import android.app.Activity
import android.graphics.BitmapFactory
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.lifecycle.lifecycleScope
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
import androidx.compose.runtime.LaunchedEffect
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
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import dev.patchpilot.store.StoreUpdates
import dev.patchpilot.data.PatchPilotData
import dev.patchpilot.data.create
import dev.patchpilot.demo.shared.DemoData
import kotlinx.coroutines.launch
import java.io.File

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        val demo = shared ?: DemoData(PatchPilotData.create(this)).also {
            shared = it
            // One session report per process start, for the dashboard's insights (ADR-0039).
            lifecycleScope.launch { it.reportSession() }
        }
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
        UpdateBanner(demo)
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

/** The store banner: the shared module's server answer, and whether Play also offers the update here. */
@Composable
fun UpdateBanner(demo: DemoData) {
    val activity = LocalContext.current as Activity
    val store = remember { StoreUpdates(activity, demo.data) }
    var latest by remember { mutableStateOf<String?>(null) }
    var play by remember { mutableStateOf("checking…") }
    var offered by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        latest = demo.storeVersion() ?: return@LaunchedEffect
        play = runCatching { store.check() }.fold(
            { if (it != null) "offers it".also { offered = true } else "has no update for this install" },
            { "can't check here (error ${it.message?.substringBefore(':') ?: it.javaClass.simpleName})" },
        )
    }
    val version = latest ?: return
    Column(
        Modifier.fillMaxWidth().background(MaterialTheme.colorScheme.primaryContainer, RoundedCornerShape(12.dp)).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text("Update available: version $version", style = MaterialTheme.typography.titleMedium, color = MaterialTheme.colorScheme.onPrimaryContainer)
        Text(
            "Play $play. Play's in-app update only runs for apps installed from Play; this demo build isn't.",
            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onPrimaryContainer,
        )
        val scope = rememberCoroutineScope()
        Button(onClick = {
            if (offered) scope.launch { store.startFlexible(activity) } else store.openStore(activity)
        }, modifier = Modifier.fillMaxWidth()) { Text(if (offered) "Update" else "Open Play listing") }
    }
}
