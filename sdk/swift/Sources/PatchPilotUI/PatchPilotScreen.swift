import PatchPilotData
import SwiftUI

/// Draws a registered custom component from its args and action; `onAction` hands a tap to the app.
public typealias CustomComponent = @MainActor (_ args: [String: ScreenArg], _ action: ScreenAction?, _ onAction: @escaping (ScreenAction) -> Void) -> AnyView

/// Draws `screen`, a signed UI screen from `PatchPilotData.screen(_:)`, with the app's SwiftUI environment (fonts,
/// tint, color scheme). Draws `fallback`, the app's built-in screen, when `screen` is nil or names a custom component
/// missing from `custom` (the "component" refusal of ui-v1). Taps hand their action to `onAction`; the SDK never
/// navigates or opens anything itself, so an `.openURL` should go to the app's own `openURL` or router. It doesn't
/// scroll: wrap it in a `ScrollView` when it is a whole screen, or place it inside one as a section.
public struct PatchPilotScreen<Fallback: View>: View {
    let screen: SignedScreen?
    let onAction: (ScreenAction) -> Void
    let custom: [String: CustomComponent]
    let fallback: () -> Fallback

    public init(_ screen: SignedScreen?, custom: [String: CustomComponent] = [:], onAction: @escaping (ScreenAction) -> Void,
                @ViewBuilder fallback: @escaping () -> Fallback) {
        self.screen = screen
        self.custom = custom
        self.onAction = onAction
        self.fallback = fallback
    }

    public var body: some View {
        if let screen, Render.customsRegistered(screen.root, Set(custom.keys)) {
            NodeView(node: screen.root, onAction: onAction, custom: custom)
        } else {
            fallback()
        }
    }
}

enum Render {
    /// True when every custom component in the tree is registered.
    static func customsRegistered(_ n: ScreenNode, _ names: Set<String>) -> Bool {
        switch n {
        case let .custom(name, _, _): return names.contains(name)
        case let .column(_, _, _, c), let .row(_, _, _, c), let .stack(_, c), let .card(_, _, c), let .list(_, c):
            return c.allSatisfy { customsRegistered($0, names) }
        default: return true
        }
    }

    static func font(_ style: String) -> Font {
        switch style {
        case "title": return .title2
        case "headline": return .headline
        case "caption": return .caption
        default: return .body
        }
    }

    static func color(_ tone: String) -> Color? {
        switch tone {
        case "muted": return .secondary
        case "accent": return .accentColor
        case "danger": return .red
        default: return nil
        }
    }

    static func horizontal(_ align: String) -> HorizontalAlignment {
        switch align {
        case "center": return .center
        case "end": return .trailing
        default: return .leading
        }
    }

    static func vertical(_ align: String) -> VerticalAlignment {
        switch align {
        case "center": return .center
        case "end": return .bottom
        default: return .top
        }
    }
}

struct NodeView: View {
    let node: ScreenNode
    let onAction: (ScreenAction) -> Void
    let custom: [String: CustomComponent]

    var body: some View {
        switch node {
        case let .text(t, style, tone, action):
            tappable(action) { Text(t.value).font(Render.font(style)).foregroundStyle(Render.color(tone).map(AnyShapeStyle.init) ?? AnyShapeStyle(.primary)) }
        case let .image(_, alt, w, h, action, file):
            tappable(action) { ImageFile(file: file, alt: alt.value, ratio: w.flatMap { w in h.map { CGFloat(w) / CGFloat($0) } }) }
        case let .button(label, style, action):
            let b = Button(label.value) { onAction(action) }
            switch style {
            case "secondary": b.buttonStyle(.bordered)
            case "plain": b.buttonStyle(.borderless)
            default: b.buttonStyle(.borderedProminent)
            }
        case let .column(gap, padding, align, children):
            VStack(alignment: Render.horizontal(align), spacing: CGFloat(gap)) { list(children, stretch: align == "stretch" ? .width : nil) }
                .padding(CGFloat(padding))
        case let .row(gap, padding, align, children):
            HStack(alignment: Render.vertical(align), spacing: CGFloat(gap)) { list(children, stretch: align == "stretch" ? .height : nil) }
                .padding(CGFloat(padding))
        case let .stack(padding, children):
            ZStack { list(children) }.padding(CGFloat(padding))
        case let .card(padding, action, children):
            tappable(action) {
                VStack(alignment: .leading) { list(children) }
                    .padding(CGFloat(padding))
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(.quaternary, in: RoundedRectangle(cornerRadius: 12))
            }
        case let .list(gap, children):
            VStack(alignment: .leading, spacing: CGFloat(gap)) { list(children, stretch: .width) }
        case let .spacer(size):
            Color.clear.frame(width: CGFloat(size), height: CGFloat(size))
        case .divider:
            Divider()
        case let .custom(name, args, action):
            custom[name]?(args, action, onAction)
        }
    }

    enum Stretch { case width, height }

    @ViewBuilder
    func list(_ children: [ScreenNode], stretch: Stretch? = nil) -> some View {
        ForEach(children.indices, id: \.self) { i in
            let v = NodeView(node: children[i], onAction: onAction, custom: custom)
            switch stretch {
            case .width: v.frame(maxWidth: .infinity, alignment: .leading)
            case .height: v.frame(maxHeight: .infinity)
            case nil: v
            }
        }
    }

    /// Content that hands `action` to the app when tapped, announced as a button; as is when there is no action.
    @ViewBuilder
    func tappable(_ action: ScreenAction?, @ViewBuilder _ content: () -> some View) -> some View {
        if let action {
            Button { onAction(action) } label: { content().contentShape(Rectangle()) }
                .buttonStyle(.plain)
                .frame(minHeight: 44)
        } else {
            content()
        }
    }
}

/// An image resource, scaled to fit the width. A file the platform can't decode (SVG) keeps its space and its
/// description.
struct ImageFile: View {
    let file: URL?
    let alt: String
    let ratio: CGFloat?

    var body: some View {
        Group {
            if let image = load() {
                image.resizable().aspectRatio(contentMode: .fit)
            } else {
                Color.clear
            }
        }
        .aspectRatio(ratio, contentMode: .fit)
        .frame(maxWidth: .infinity)
        .accessibilityElement()
        .accessibilityLabel(alt)
        .accessibilityAddTraits(.isImage)
    }

    func load() -> Image? {
        guard let path = file?.path else { return nil }
        #if canImport(UIKit)
        return UIImage(contentsOfFile: path).map(Image.init(uiImage:))
        #else
        return NSImage(contentsOfFile: path).map(Image.init(nsImage:))
        #endif
    }
}
