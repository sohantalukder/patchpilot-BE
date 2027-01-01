# ui-v1: signed UI screens

Status: draft, ADR-0035. Reference parser: `internal/signing/ui.go` (`ParseScreen`, `Screen.Resolve`). Shared vectors: `docs/spec/vectors/ui-v1.json`.

A screen is a tree of components from a fixed catalog that the app's store build already contains. It is data: nothing in it runs. Screens travel as resources of an ordinary data revision (`docs/spec/data-protocol-v1.md`), so they are signed with the content key, rolled out with deployment steps signed with the deployment key, and withdrawn like any other data.

## Where screens live

- The screen `<id>` is the resource at path `ui/<id>.json`, content type `application/json`, in the active data revision.
- The device verifies the revision first (data protocol), then reads the file, checks its SHA-256 against the signed manifest as for every resource, then parses and resolves it as below.
- A screen that fails any step is not shown. The app shows its built-in screen instead, as it does when there is no revision, the revision has no such screen, or the data is withdrawn.

## Document

Strict JSON as in the data protocol: UTF-8, no duplicate member names, no unknown members, no trailing data. At most 262,144 bytes.

```json
{
  "ui": 1,
  "screen": "home",
  "catalog": 1,
  "root": { "type": "column", "props": { "gap": 12 }, "children": [ ... ] }
}
```

| Member | Rule |
|---|---|
| `ui` | Must be `1`. |
| `screen` | `^[a-z0-9][a-z0-9-]{0,38}$`, and equal to the file name without `.json`. |
| `catalog` | 1 to 1000. A device that renders an older catalog refuses the screen (`component`). |
| `root` | A node. |

A node has `type` (required), `props` (an object, optional), `children` (an array of nodes, containers only) and `action` (where the type allows one).

## Values

- **Text** is a JSON string of at most 4,096 bytes, or a binding `{"$config": "<key>"}` to a `string` config value of the same revision. Config keys follow the data protocol: `^[a-z][a-zA-Z0-9_.]{0,63}$`.
- **Spacing** (`gap`, `padding`) is an integer 0 to 64, in density-independent points.
- **Enums** are exact lowercase strings from the lists below. A missing optional prop takes the first value listed.

## Catalog 1

| Type | Props | Children | Action |
|---|---|---|---|
| `text` | `value` text (required); `style`: body, title, headline, caption; `tone`: default, muted, accent, danger | no | allowed |
| `image` | `src` resource path (required); `alt` text (required); `width` and `height` 1 to 10000, both or neither (an aspect ratio) | no | allowed |
| `button` | `label` text (required); `style`: primary, secondary, plain | no | required |
| `column`, `row` | `gap`, `padding`; `align`: start, center, end, stretch | 0 to 200 | no |
| `stack` | `padding` (children drawn on top of each other) | 0 to 200 | no |
| `card` | `padding` | 0 to 200 | allowed |
| `list` | `gap` (each child is one item) | 0 to 200 | no |
| `spacer` | `size` 0 to 256 | no | no |
| `divider` | none | no | no |
| `custom` | `name` (a config-key-shaped name the app registered, required); `args` up to 16 strings, integers or booleans | no | allowed |

Colors, fonts and sizes come from the app's own theme through `style` and `tone`. A screen can't set raw colors or fonts.

A `custom` node renders a component the app registered under that name. If the app registered none, the device refuses the screen (`component`) when it renders.

## Actions

An action is an object with exactly one of:

| Member | Value | The app receives |
|---|---|---|
| `navigate` | a route, `^/[a-z0-9/_-]{0,127}$` | the route, for its own router |
| `openUrl` | a config key whose `string` value is an `https` URL with a host and no user info | the URL, after the device checks it |
| `call` | a name, config-key-shaped; optional `args` up to 16 strings, integers or booleans | the name and args, for a handler the app registered |

The SDK never acts on its own: it hands the action to the app. Routes and call names the app does not handle are ignored by the app.

## Limits

| Limit | Value |
|---|---|
| Document | 262,144 bytes |
| Components | 2,000 |
| Depth | 24 (the root is depth 1) |
| Children per component | 200 |
| String | 4,096 bytes |
| Args | 16 |

## Checks, in order, and failure classes

1. Size, then strict JSON and the member rules above: `limit` for size, `parse` for everything else.
2. `ui`, `screen` and `catalog` range: `parse`. Catalog newer than the device renders: `component`.
3. Each node, depth first: count and depth (`limit`); a known type (`component`); children only on containers (`parse`); props decoded strictly against the type with ranges and enums (`parse`), string sizes (`limit`), binding keys (`binding`), image paths as data-protocol artifact paths and not under `ui/` (`path`); action rules (`action`, or `binding` for an `openUrl` key that is not key-shaped).
4. Resolve against the revision: every text binding names a `string` config value; every `openUrl` names a `string` value holding an `https` URL (`binding`); every image `src` is a resource of the revision with an `image/*` content type (`path`).

Vectors list the first failure class each document must produce. The Kotlin and Swift SDKs must pass every vector before they render screens. As Go's decoder does, a member set to `null` counts as absent, and the whole document is decoded (step 1) before any node is checked.

PatchPilot runs the same checks, for catalog 1, when a revision that carries the screen is drafted, and refuses the draft with the failure class (ADR-0035 amendment).

## Resolved form

Hosts that draw a screen outside the SDK that checked it (the Flutter plugin, the console preview) receive it resolved: the same document shape with every prop present (the defaults above filled in), each text as a plain string, an image's `src` replaced by `file` (a local file path on a device, the resource path in the console), `openUrl` holding the checked URL, a node's `action` and `children` only where they apply, and `args` in key order with integers in canonical form. Only `"`, `\` and control characters are escaped. `docs/spec/vectors/ui-v1-resolved.json` is the first vector resolved with files under `/files/`; the Go, Kotlin and Swift writers must produce it byte for byte.
