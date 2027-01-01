package dev.patchpilot.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.runComposeUiTest
import dev.patchpilot.data.ScreenAction
import dev.patchpilot.data.ScreenNode
import dev.patchpilot.data.SignedScreen
import dev.patchpilot.data.ScreenText
import kotlin.test.Test
import kotlin.test.assertEquals

@OptIn(ExperimentalTestApi::class)
class PatchPilotScreenTest {
    private val cart = ScreenAction.Call("addToCart", mapOf("sku" to "brunch-box"))
    private val terms = ScreenAction.OpenUrl("promo.terms_url", "https://example.com/terms")

    private fun screen(vararg extra: ScreenNode) = SignedScreen(
        "home", 1,
        ScreenNode.Column(
            12, 16, "start",
            listOf(
                ScreenNode.Text(ScreenText("Weekend menu"), "title", "default", null),
                ScreenNode.Text(ScreenText("Free delivery", "promo.subtitle"), "body", "muted", null),
                ScreenNode.Image("images/brunch.svg", ScreenText("A brunch table"), 16, 9, null, "/missing/brunch.svg"),
                ScreenNode.Row(8, 0, "center", listOf(
                    ScreenNode.Button(ScreenText("Order now"), "primary", ScreenAction.Navigate("/menu/brunch")),
                    ScreenNode.Button(ScreenText("Terms"), "plain", terms),
                )),
                ScreenNode.Divider,
                ScreenNode.Spacer(8),
                ScreenNode.Card(12, cart, listOf(ScreenNode.Text(ScreenText("Brunch box"), "body", "default", null))),
                ScreenNode.ListOf(4, listOf(ScreenNode.Text(ScreenText("Item"), "caption", "accent", null))),
                ScreenNode.Stack(0, emptyList()),
                *extra,
            ),
        ),
    )

    @Test
    fun drawsEveryComponentAndHandsTapsToTheApp() = runComposeUiTest {
        val taps = mutableListOf<ScreenAction>()
        setContent {
            Column(Modifier.verticalScroll(rememberScrollState())) { PatchPilotScreen(screen(), { taps += it }) { Text("built-in") } }
        }
        onNodeWithText("Weekend menu").assertExists()
        onNodeWithText("Free delivery").assertExists()
        onNodeWithContentDescription("A brunch table").assertExists()
        onNodeWithText("Order now").performClick()
        onNodeWithText("Terms").performClick()
        onNodeWithText("Brunch box").performScrollTo().performClick()
        onNodeWithText("built-in").assertDoesNotExist()
        assertEquals(listOf(ScreenAction.Navigate("/menu/brunch"), terms, cart), taps)
    }

    @Test
    fun customComponentsDrawWhenRegistered() = runComposeUiTest {
        val badge = ScreenNode.Custom("loyaltyBadge", mapOf("tier" to "gold"), null)
        setContent {
            PatchPilotScreen(screen(badge), {}, custom = mapOf("loyaltyBadge" to { n, _ -> Text("Tier ${n.args["tier"]}") })) { Text("built-in") }
        }
        onNodeWithText("Tier gold").assertExists()
    }

    @Test
    fun anUnregisteredCustomComponentOrNoScreenShowsTheBuiltInScreen() = runComposeUiTest {
        setContent { PatchPilotScreen(screen(ScreenNode.Custom("loyaltyBadge", emptyMap(), null)), {}) { Text("built-in") } }
        onNodeWithText("built-in").assertExists()
        onNodeWithText("Weekend menu").assertDoesNotExist()
    }

    @Test
    fun noScreenShowsTheBuiltInScreen() = runComposeUiTest {
        setContent { PatchPilotScreen(null, {}) { Text("built-in") } }
        onNodeWithText("built-in").assertExists()
    }

    @Test
    fun aTappableTextIsAButton() = runComposeUiTest {
        setContent { PatchPilotScreen(SignedScreen("home", 1, ScreenNode.Text(ScreenText("Open"), "body", "default", terms)), {}) { } }
        onNodeWithText("Open").assertHasClickAction()
    }
}
