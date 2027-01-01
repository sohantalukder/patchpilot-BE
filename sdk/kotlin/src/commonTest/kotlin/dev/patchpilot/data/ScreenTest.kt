package dev.patchpilot.data

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/** The shared ui-v1 vectors (docs/spec/vectors/ui-v1.json), as runScreenVector in internal/signing/ui_test.go. */
class ScreenTest {
    private val file = Protocol.obj(Json.parse(Fs.read("$VECTORS_DIR/ui-v1.json") ?: error("missing ui-v1.json")))

    private fun run(v: Map<String, Any?>): SignedScreen {
        val s = Screens.parse(Protocol.str(v["document"]).encodeToByteArray(), Protocol.long(file["supportedCatalog"]).toInt())
        val config = Protocol.obj(v["config"]).mapValues { Values.parse(it.value) }
        val types = Protocol.obj(v["resources"]).mapValues { Protocol.str(it.value) }
        return Screens.resolve(s, config, types) { "/files/$it" }
    }

    @Test
    fun vectors() {
        val vectors = Protocol.list(file["vectors"])
        val failures = mutableListOf<String>()
        for (raw in vectors) {
            val v = Protocol.obj(raw)
            val got = try { run(v); "ok" } catch (f: Fail) { f.code }
            if (got != v["expect"]) failures += "${v["name"]}: got $got, want ${v["expect"]}"
        }
        assertEquals(59, vectors.size)
        assertTrue(failures.isEmpty(), failures.joinToString("\n"))
    }

    @Test
    fun resolvedScreenHoldsWhatTheRendererDraws() {
        val s = run(Protocol.obj(Protocol.list(file["vectors"])[0]))
        val root = s.root as ScreenNode.Column
        assertEquals(12, root.gap)
        assertEquals("start", root.align)
        assertEquals(ScreenText("Free delivery on orders over \$20", "promo.subtitle"), (root.children[1] as ScreenNode.Text).value)
        assertEquals("/files/images/brunch.png", (root.children[2] as ScreenNode.Image).file)
        val terms = (root.children[3] as ScreenNode.Row).children[1] as ScreenNode.Button
        assertEquals(ScreenAction.OpenUrl("promo.terms_url", "https://example.com/terms"), terms.action)
        val card = root.children[6] as ScreenNode.Card
        assertEquals(ScreenAction.Call("addToCart", mapOf("sku" to "brunch-box", "qty" to 1L, "gift" to false)), card.action)
    }

    /** The first vector, resolved with files under /files, is the shared fixture ScreenTests.swift checks too. */
    @Test
    fun resolvedJsonForBridges() {
        val want = Fs.read("$VECTORS_DIR/ui-v1-resolved.json")!!.decodeToString().trim()
        assertEquals(want, run(Protocol.obj(Protocol.list(file["vectors"])[0])).toJson())
    }

    @Test
    fun httpsUrls() {
        for (u in listOf("https://example.com", "HTTPS://example.com/a?b#c", "https://example.com:8443/x", "https://[::1]/")) assertTrue(Screens.httpsUrl(u), u)
        for (u in listOf("http://example.com", "https://", "https://user@example.com", "https:///x", "https://exa mple.com", "https://example.com:80a", "javascript:alert(1)")) {
            assertTrue(!Screens.httpsUrl(u), u)
        }
    }
}

