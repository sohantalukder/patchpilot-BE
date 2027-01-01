package dev.patchpilot.data

/**
 * Text on a screen: a literal, or a binding to a string config value of the same revision ([key] set). After
 * [PatchPilotData.screen] resolves the screen, [value] holds the text to show in both cases.
 */
public data class ScreenText(val value: String, val key: String? = null)

/** What a tap asks the app to do (ui-v1 "Actions"). The SDK never acts on its own. */
public sealed interface ScreenAction {
    /** A route for the app's own router. */
    public data class Navigate(val route: String) : ScreenAction

    /** An https URL from the config value [key]; [url] is set once the screen is resolved. */
    public data class OpenUrl(val key: String, val url: String = "") : ScreenAction

    /** A handler the app registered, with up to 16 String, Long or Boolean args. */
    public data class Call(val name: String, val args: Map<String, Any>) : ScreenAction
}

/** One component of catalog 1 (ui-v1 "Catalog 1"). Missing optional props hold the first value the spec lists. */
public sealed interface ScreenNode {
    public data class Text(val value: ScreenText, val style: String, val tone: String, val action: ScreenAction?) : ScreenNode

    /** [src] is the resource path; [file] its local file once resolved. Width and height give an aspect ratio. */
    public data class Image(val src: String, val alt: ScreenText, val width: Int?, val height: Int?, val action: ScreenAction?, val file: String = "") : ScreenNode

    public data class Button(val label: ScreenText, val style: String, val action: ScreenAction) : ScreenNode

    public data class Column(val gap: Int, val padding: Int, val align: String, val children: List<ScreenNode>) : ScreenNode

    public data class Row(val gap: Int, val padding: Int, val align: String, val children: List<ScreenNode>) : ScreenNode

    public data class Stack(val padding: Int, val children: List<ScreenNode>) : ScreenNode

    public data class Card(val padding: Int, val action: ScreenAction?, val children: List<ScreenNode>) : ScreenNode

    public data class ListOf(val gap: Int, val children: List<ScreenNode>) : ScreenNode

    public data class Spacer(val size: Int) : ScreenNode

    public data object Divider : ScreenNode

    public data class Custom(val name: String, val args: Map<String, Any>, val action: ScreenAction?) : ScreenNode
}

/** A checked ui-v1 screen. It holds data only; nothing in it runs. */
public data class SignedScreen(val id: String, val catalog: Int, val root: ScreenNode)

/**
 * ui-v1 (docs/spec/ui-v1.md): parse and resolve a screen. Mirrors internal/signing/ui.go check for check and in the
 * same order, so each document fails with the same class as the Go reference and the shared vectors. As in Go's
 * decoder, a member set to null counts as absent.
 */
public object Screens {
    /** The newest catalog this SDK renders. */
    public const val CATALOG: Int = 1
    internal const val MAX_BYTES = 256 * 1024
    private const val MAX_NODES = 2000
    private const val MAX_DEPTH = 24
    private const val MAX_CHILDREN = 200
    private const val MAX_STRING = 4096
    private const val MAX_ARGS = 16
    private const val MAX_CATALOG = 1000
    private val ROUTE = Regex("/[a-z0-9/_-]{0,127}")
    private val CONTAINERS = setOf("column", "row", "stack", "card", "list")
    private val ACTION = mapOf("text" to "allowed", "image" to "allowed", "button" to "required", "card" to "allowed", "custom" to "allowed")
    private val TYPES = setOf("text", "image", "button", "column", "row", "stack", "card", "list", "spacer", "divider", "custom")

    /** Parses [doc] for a device rendering catalogs up to [catalog]. Throws [Fail] with the failure class. */
    internal fun parse(doc: ByteArray, catalog: Int = CATALOG): SignedScreen {
        if (doc.size > MAX_BYTES) throw Fail("limit")
        val raw = Json.parse(doc, deepFail = "limit")
        // The whole document is decoded before any rule is checked, as Go decodes into its structs first.
        val top = members(raw, setOf("ui", "screen", "catalog", "root"))
        val rawRoot = top["root"]
        shape(rawRoot)
        val ui = top["ui"]?.let { int(it) } ?: 0
        val id = top["screen"]?.let { Protocol.str(it) } ?: ""
        val cat = top["catalog"]?.let { int(it) } ?: 0
        when {
            ui != 1L -> throw Fail("parse")
            !Protocol.CHANNEL.matches(id) -> throw Fail("parse")
            cat !in 1..MAX_CATALOG -> throw Fail("parse")
            cat > catalog -> throw Fail("component")
        }
        val count = intArrayOf(0)
        return SignedScreen(id, cat.toInt(), node(rawRoot, 1, count))
    }

    /** Node and action structure everywhere in the tree; props stay raw until their node is checked. */
    private fun shape(v: Any?) {
        val n = members(v ?: emptyMap<String, Any?>(), setOf("type", "props", "children", "action"))
        n["type"]?.let { Protocol.str(it) }
        n["props"]?.let { if (it !is Map<*, *>) throw Fail("parse") }
        n["action"]?.let { a ->
            val m = members(a, setOf("navigate", "openUrl", "call", "args"))
            listOf("navigate", "openUrl", "call").forEach { k -> m[k]?.let { Protocol.str(it) } }
            m["args"]?.let { Protocol.obj(it) }
        }
        n["children"]?.let { c -> Protocol.list(c).forEach { if (it == null) throw Fail("parse"); shape(it) } }
    }

    private fun node(v: Any?, depth: Int, count: IntArray): ScreenNode {
        if (++count[0] > MAX_NODES) throw Fail("limit")
        if (depth > MAX_DEPTH) throw Fail("limit")
        val n = members(v ?: emptyMap<String, Any?>(), setOf("type", "props", "children", "action"))
        val type = n["type"]?.let { Protocol.str(it) } ?: ""
        if (type !in TYPES) throw Fail("component")
        val rawChildren = n["children"]?.let { Protocol.list(it) }
        if (rawChildren != null && type !in CONTAINERS) throw Fail("parse")
        if ((rawChildren?.size ?: 0) > MAX_CHILDREN) throw Fail("limit")
        val make = Props(type, n["props"]).check()
        val rawAction = n["action"]
        val kind = ACTION[type]
        when {
            rawAction != null && kind == null -> throw Fail("action")
            rawAction == null && kind == "required" -> throw Fail("action")
        }
        val action = rawAction?.let { action(it) }
        val children = rawChildren?.map { node(it, depth + 1, count) } ?: emptyList()
        return make(action, children)
    }

    /** One node's props: decoded strictly first (parse), then checked in the order of Go's checkProps. */
    private class Props(val type: String, raw: Any?) {
        val m: Map<String, Any?> = members(raw ?: emptyMap<String, Any?>(), ALLOWED.getValue(type))
        val decoded = HashMap<String, Any?>()

        init {
            for ((k, v) in m) {
                if (v == null) continue
                decoded[k] = when (k) {
                    "value", "label", "alt" -> text(v)
                    "gap", "padding", "size", "width", "height" -> int(v)
                    "args" -> Protocol.obj(v)
                    else -> Protocol.str(v)
                }
            }
        }

        fun str(k: String) = decoded[k] as String? ?: ""
        fun num(k: String) = (decoded[k] as Long?)
        fun txt(k: String) = decoded[k] as ScreenText?

        /** Checks the props and returns how to build the node once its action and children are checked. */
        fun check(): (ScreenAction?, List<ScreenNode>) -> ScreenNode {
            fun bad(): Nothing = throw Fail("parse")
            fun range(k: String, hi: Long) = num(k)?.also { if (it !in 0..hi) bad() }?.toInt() ?: 0
            fun enum(k: String, vararg options: String) = str(k).also { if (it != "" && it !in options) bad() }.ifEmpty { options[0] }
            return when (type) {
                "text" -> {
                    val value = txt("value") ?: bad()
                    val style = enum("style", "body", "title", "headline", "caption")
                    val tone = enum("tone", "default", "muted", "accent", "danger")
                    checkText(value).let { v -> { a, _ -> ScreenNode.Text(v, style, tone, a) } }
                }
                "image" -> {
                    val alt = txt("alt") ?: bad()
                    val src = str("src")
                    try { Protocol.checkPath(src) } catch (_: Fail) { throw Fail("path") }
                    if (src.startsWith("ui/")) throw Fail("path")
                    val w = num("width")
                    val h = num("height")
                    if ((w != null && w !in 1..10000) || (h != null && h !in 1..10000) || (w == null) != (h == null)) bad()
                    checkText(alt).let { t -> { a, _ -> ScreenNode.Image(src, t, w?.toInt(), h?.toInt(), a) } }
                }
                "button" -> {
                    val label = txt("label") ?: bad()
                    val style = enum("style", "primary", "secondary", "plain")
                    checkText(label).let { l -> { a, _ -> ScreenNode.Button(l, style, a!!) } }
                }
                "column", "row" -> {
                    val gap = range("gap", 64)
                    val padding = range("padding", 64)
                    val align = enum("align", "start", "center", "end", "stretch")
                    if (type == "column") { _, c -> ScreenNode.Column(gap, padding, align, c) } else { _, c -> ScreenNode.Row(gap, padding, align, c) }
                }
                "stack" -> range("padding", 64).let { p -> { _, c -> ScreenNode.Stack(p, c) } }
                "card" -> range("padding", 64).let { p -> { a, c -> ScreenNode.Card(p, a, c) } }
                "list" -> range("gap", 64).let { g -> { _, c -> ScreenNode.ListOf(g, c) } }
                "spacer" -> range("size", 256).let { z -> { _, _ -> ScreenNode.Spacer(z) } }
                "divider" -> { _, _ -> ScreenNode.Divider }
                else -> {
                    if (!Data.KEY.matches(str("name"))) bad()
                    val args = args(decoded["args"])
                    return { a, _ -> ScreenNode.Custom(str("name"), args, a) }
                }
            }
        }

        companion object {
            val ALLOWED = mapOf(
                "text" to setOf("value", "style", "tone"),
                "image" to setOf("src", "alt", "width", "height"),
                "button" to setOf("label", "style"),
                "column" to setOf("gap", "padding", "align"),
                "row" to setOf("gap", "padding", "align"),
                "stack" to setOf("padding"),
                "card" to setOf("padding"),
                "list" to setOf("gap"),
                "spacer" to setOf("size"),
                "divider" to emptySet(),
                "custom" to setOf("name", "args"),
            )
        }
    }

    private fun text(v: Any): ScreenText {
        if (v is String) return ScreenText(v)
        val b = members(v, setOf("\$config"))
        return ScreenText("", b["\$config"]?.let { Protocol.str(it) } ?: "")
    }

    private fun checkText(t: ScreenText): ScreenText {
        if (t.key != null) {
            if (!Data.KEY.matches(t.key)) throw Fail("binding")
        } else {
            checkString(t.value)
        }
        return t
    }

    private fun checkString(s: String) {
        if (Codec.utf8Length(s) > MAX_STRING) throw Fail("limit")
    }

    private fun action(v: Any): ScreenAction {
        val m = members(v, setOf("navigate", "openUrl", "call", "args"))
        val nav = m["navigate"] as String? ?: ""
        val url = m["openUrl"] as String? ?: ""
        val call = m["call"] as String? ?: ""
        val rawArgs = m["args"]
        when {
            listOf(nav, url, call).count { it != "" } != 1 -> throw Fail("action")
            rawArgs != null && call == "" -> throw Fail("action")
            nav != "" && !ROUTE.matches(nav) -> throw Fail("action")
            url != "" && !Data.KEY.matches(url) -> throw Fail("binding")
            call != "" && !Data.KEY.matches(call) -> throw Fail("action")
        }
        val args = try { args(rawArgs) } catch (_: Fail) { throw Fail("action") }
        return when {
            nav != "" -> ScreenAction.Navigate(nav)
            url != "" -> ScreenAction.OpenUrl(url)
            else -> ScreenAction.Call(call, args)
        }
    }

    /** Up to 16 scalar args: strings, integers and booleans. */
    private fun args(v: Any?): Map<String, Any> {
        val m = Protocol.obj(v ?: return emptyMap())
        if (m.size > MAX_ARGS) throw Fail("limit")
        return m.mapValues { (k, x) ->
            if (!Data.KEY.matches(k)) throw Fail("parse")
            when (x) {
                is String -> x.also { checkString(it) }
                is Boolean -> x
                is JsonNumber -> int(x)
                else -> throw Fail("parse")
            }
        }
    }

    /** An integer as Go decodes one: no fraction or exponent, within 64 bits. */
    private fun int(v: Any?): Long {
        val raw = (v as? JsonNumber)?.raw ?: throw Fail("parse")
        if (!Regex("-?(0|[1-9][0-9]*)").matches(raw)) throw Fail("parse")
        return raw.toLongOrNull() ?: throw Fail("parse")
    }

    /** An object with only [allowed] members; null members are dropped, as Go treats them as absent. */
    private fun members(v: Any?, allowed: Set<String>): Map<String, Any?> {
        val o = Protocol.obj(v)
        if (!allowed.containsAll(o.keys)) throw Fail("parse")
        return o.filterValues { it != null }
    }

    /**
     * Checks [s] against its revision: every text binding names a string config value, every openUrl a string value
     * holding an https URL, every image a resource with an image content type. Returns the screen with texts, URLs
     * and image files filled in. [file] maps a resource path to its local file.
     */
    internal fun resolve(s: SignedScreen, config: Map<String, ConfigValue>, contentTypes: Map<String, String>, file: (String) -> String): SignedScreen {
        fun str(key: String) = (config[key] as? StringValue)?.value ?: throw Fail("binding")
        fun text(t: ScreenText) = if (t.key == null) t else t.copy(value = str(t.key))
        fun action(a: ScreenAction?) = if (a is ScreenAction.OpenUrl) a.copy(url = str(a.key).also { if (!httpsUrl(it)) throw Fail("binding") }) else a
        fun node(n: ScreenNode): ScreenNode = when (n) {
            is ScreenNode.Text -> n.copy(value = text(n.value), action = action(n.action))
            is ScreenNode.Image -> {
                val alt = text(n.alt)
                if (contentTypes[n.src]?.startsWith("image/") != true) throw Fail("path")
                n.copy(alt = alt, action = action(n.action), file = file(n.src))
            }
            is ScreenNode.Button -> n.copy(label = text(n.label), action = action(n.action)!!)
            is ScreenNode.Column -> n.copy(children = n.children.map(::node))
            is ScreenNode.Row -> n.copy(children = n.children.map(::node))
            is ScreenNode.Stack -> n.copy(children = n.children.map(::node))
            is ScreenNode.Card -> n.copy(action = action(n.action), children = n.children.map(::node))
            is ScreenNode.ListOf -> n.copy(children = n.children.map(::node))
            is ScreenNode.Custom -> n.copy(action = action(n.action))
            is ScreenNode.Spacer, ScreenNode.Divider -> n
        }
        return s.copy(root = node(s.root))
    }

    /**
     * An absolute https URL with a host and no user info. Stricter than Go's url.Parse on odd input (spaces, control
     * characters, odd host characters), which only means a device refuses a few URLs the CLI let through.
     */
    internal fun httpsUrl(u: String): Boolean {
        if (!u.startsWith("https://", ignoreCase = true) || u.any { it <= ' ' || it == '\u007f' }) return false
        val authority = u.substring(8).takeWhile { it != '/' && it != '?' && it != '#' }
        val host = authority.substringBeforeLast(':').takeIf { ':' in authority && !authority.endsWith(']') } ?: authority
        val port = if (host.length < authority.length) authority.substring(host.length + 1) else ""
        return authority.isNotEmpty() && '@' !in authority && host.isNotEmpty() &&
            host.all { it.isLetterOrDigit() || it in "-._[]:" } && port.all { it in '0'..'9' }
    }
}

/**
 * The resolved screen as JSON, for hosts that draw it outside Kotlin (the Flutter plugin). The shape is ui-v1's with
 * every prop filled in: texts are plain strings, an image has `file`, and `openUrl` holds the URL (ui-v1, "Resolved
 * form").
 */
public fun SignedScreen.toJson(): String =
    JsonOut.write(linkedMapOf("ui" to 1, "screen" to id, "catalog" to catalog, "root" to nodeJson(root)))

private fun actionJson(a: ScreenAction?): Map<String, Any?>? = when (a) {
    null -> null
    is ScreenAction.Navigate -> mapOf("navigate" to a.route)
    is ScreenAction.OpenUrl -> mapOf("openUrl" to a.url)
    is ScreenAction.Call -> linkedMapOf("call" to a.name, "args" to sorted(a.args))
}

private fun nodeJson(n: ScreenNode): Map<String, Any?> {
    fun node(type: String, props: Map<String, Any?>, action: ScreenAction? = null, children: List<ScreenNode>? = null) =
        linkedMapOf("type" to type, "props" to props, "action" to actionJson(action), "children" to children?.map(::nodeJson))
    return when (n) {
        is ScreenNode.Text -> node("text", mapOf("value" to n.value.value, "style" to n.style, "tone" to n.tone), n.action)
        is ScreenNode.Image -> node("image", mapOf("file" to n.file, "alt" to n.alt.value, "width" to n.width, "height" to n.height), n.action)
        is ScreenNode.Button -> node("button", mapOf("label" to n.label.value, "style" to n.style), n.action)
        is ScreenNode.Column -> node("column", mapOf("gap" to n.gap, "padding" to n.padding, "align" to n.align), children = n.children)
        is ScreenNode.Row -> node("row", mapOf("gap" to n.gap, "padding" to n.padding, "align" to n.align), children = n.children)
        is ScreenNode.Stack -> node("stack", mapOf("padding" to n.padding), children = n.children)
        is ScreenNode.Card -> node("card", mapOf("padding" to n.padding), n.action, n.children)
        is ScreenNode.ListOf -> node("list", mapOf("gap" to n.gap), children = n.children)
        is ScreenNode.Spacer -> node("spacer", mapOf("size" to n.size))
        ScreenNode.Divider -> node("divider", emptyMap())
        is ScreenNode.Custom -> node("custom", mapOf("name" to n.name, "args" to sorted(n.args)), n.action)
    }
}

/** Args in key order, as the Swift SDK writes them (keys are ASCII, so UTF-16 and byte order agree). */
private fun sorted(args: Map<String, Any>): Map<String, Any> = args.entries.sortedBy { it.key }.associate { it.toPair() }
