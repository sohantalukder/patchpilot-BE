package dev.patchpilot.ui

import androidx.compose.foundation.Image
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.minimumInteractiveComponentSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import dev.patchpilot.data.ScreenAction
import dev.patchpilot.data.ScreenNode
import dev.patchpilot.data.SignedScreen

/** Draws a registered custom component. It gets the node (name, args, action) and handles its own taps. */
public typealias CustomComponent = @Composable (node: ScreenNode.Custom, onAction: (ScreenAction) -> Unit) -> Unit

/**
 * Draws [screen], a signed UI screen from `PatchPilotData.screen(id)`, with the app's MaterialTheme. Draws [fallback],
 * the app's built-in screen, when [screen] is null or names a custom component missing from [custom] (the "component"
 * refusal of ui-v1). Taps hand their action to [onAction]; the SDK never navigates or opens anything itself, so an
 * `OpenUrl` should go to the app's own browser or intent code. It doesn't scroll: wrap it in a scrolling container when
 * it is a whole screen, or place it inside one as a section.
 */
@Composable
public fun PatchPilotScreen(
    screen: SignedScreen?,
    onAction: (ScreenAction) -> Unit,
    modifier: Modifier = Modifier,
    custom: Map<String, CustomComponent> = emptyMap(),
    fallback: @Composable () -> Unit,
) {
    if (screen == null || !Render.customsRegistered(screen.root, custom.keys)) {
        fallback()
        return
    }
    Node(screen.root, onAction, custom, modifier)
}

internal object Render {
    /** True when every custom component in the tree is registered. */
    fun customsRegistered(n: ScreenNode, names: Set<String>): Boolean = when (n) {
        is ScreenNode.Custom -> n.name in names
        is ScreenNode.Column -> n.children.all { customsRegistered(it, names) }
        is ScreenNode.Row -> n.children.all { customsRegistered(it, names) }
        is ScreenNode.Stack -> n.children.all { customsRegistered(it, names) }
        is ScreenNode.Card -> n.children.all { customsRegistered(it, names) }
        is ScreenNode.ListOf -> n.children.all { customsRegistered(it, names) }
        else -> true
    }
}

@Composable
private fun Node(n: ScreenNode, onAction: (ScreenAction) -> Unit, custom: Map<String, CustomComponent>, modifier: Modifier) {
    fun Modifier.tap(a: ScreenAction?) = if (a == null) this else minimumInteractiveComponentSize().clickable(role = Role.Button) { onAction(a) }
    val children: @Composable (List<ScreenNode>, Modifier) -> Unit = { list, m -> list.forEach { Node(it, onAction, custom, m) } }
    when (n) {
        is ScreenNode.Text -> Text(
            n.value.value,
            modifier.tap(n.action),
            style = when (n.style) {
                "title" -> MaterialTheme.typography.titleLarge
                "headline" -> MaterialTheme.typography.headlineSmall
                "caption" -> MaterialTheme.typography.bodySmall
                else -> MaterialTheme.typography.bodyLarge
            },
            color = when (n.tone) {
                "muted" -> MaterialTheme.colorScheme.onSurfaceVariant
                "accent" -> MaterialTheme.colorScheme.primary
                "danger" -> MaterialTheme.colorScheme.error
                else -> MaterialTheme.colorScheme.onSurface
            },
        )
        is ScreenNode.Image -> {
            val bitmap = remember(n.file) { decodeImage(n.file) }
            val sized = if (n.width != null && n.height != null) modifier.fillMaxWidth().aspectRatio(n.width!!.toFloat() / n.height!!) else modifier.fillMaxWidth()
            if (bitmap != null) {
                Image(bitmap, n.value(), sized.tap(n.action), contentScale = ContentScale.Fit)
            } else {
                // A file this platform can't decode (SVG) keeps its space and its description.
                Box(sized.tap(n.action).semantics { contentDescription = n.value() })
            }
        }
        is ScreenNode.Button -> {
            val click = { onAction(n.action) }
            when (n.style) {
                "secondary" -> OutlinedButton(click, modifier) { Text(n.label.value) }
                "plain" -> TextButton(click, modifier) { Text(n.label.value) }
                else -> Button(click, modifier) { Text(n.label.value) }
            }
        }
        is ScreenNode.Column -> Column(
            modifier.padding(n.padding.dp),
            verticalArrangement = Arrangement.spacedBy(n.gap.dp),
            horizontalAlignment = when (n.align) {
                "center" -> Alignment.CenterHorizontally
                "end" -> Alignment.End
                else -> Alignment.Start
            },
        ) { children(n.children, if (n.align == "stretch") Modifier.fillMaxWidth() else Modifier) }
        is ScreenNode.Row -> Row(
            modifier.padding(n.padding.dp).let { if (n.align == "stretch") it.height(IntrinsicSize.Min) else it },
            horizontalArrangement = Arrangement.spacedBy(n.gap.dp),
            verticalAlignment = when (n.align) {
                "center" -> Alignment.CenterVertically
                "end" -> Alignment.Bottom
                else -> Alignment.Top
            },
        ) { children(n.children, if (n.align == "stretch") Modifier.fillMaxHeight() else Modifier) }
        is ScreenNode.Stack -> Box(modifier.padding(n.padding.dp)) { children(n.children, Modifier) }
        is ScreenNode.Card -> {
            val body: @Composable () -> Unit = { Column(Modifier.padding(n.padding.dp)) { children(n.children, Modifier) } }
            val a = n.action
            if (a != null) Card(onClick = { onAction(a) }, modifier = modifier) { body() } else Card(modifier) { body() }
        }
        is ScreenNode.ListOf -> Column(modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(n.gap.dp)) {
            children(n.children, Modifier.fillMaxWidth())
        }
        is ScreenNode.Spacer -> Spacer(modifier.size(n.size.dp))
        ScreenNode.Divider -> HorizontalDivider(modifier)
        is ScreenNode.Custom -> Box(modifier) { custom.getValue(n.name)(n, onAction) }
    }
}

private fun ScreenNode.Image.value() = alt.value

/** The image file's pixels, or null when the platform can't decode it. */
internal expect fun decodeImage(file: String): ImageBitmap?
