# Dependencies and attribution

GitHub repository sync uses the user's Git or optional publisher-supplied
[MinGit, Git LFS and Git Credential Manager](git-sync/README.md), downloaded only when needed

Quad retopology runs the official [AutoRemesher 1.2.0](autoremesher/README.md) release, MIT, downloaded on request and never bundled.

[Three.js, Deno, openclare and F3D](whiteboard-3d/README.md) are optional whiteboard resources, downloaded separately and not bundled.

Local background removal uses [onnxruntime_purego v1.28.0](https://github.com/getcharzp/onnxruntime_purego/tree/v1.28.0) under its [MIT license](onnxruntime-purego/LICENSE). Neither the model weights nor the ONNX Runtime binaries are bundled. Optional downloads, pinned sources, platform support and license details are listed in [Optional resources](../docs/optional-resources.md).

FreeFolio uses `github.com/egoist/mygo` v0.11.1 for native windows, UI primitives,
text shaping and system input transport. Its module cache stays untouched.

Six workflows follow Quiet.md at `dfdf6da369eb0432a7f6c9024ca4f5c7605de4da`:
font browsing, unused-attachment review, formatted history, library migration,
quick capture and three-way block merging. Algorithm ports and SiYuan text
fixtures use [Quiet.md's MIT notice](quiet-md/LICENSE). No Nucleo icons, branding
or GPUI runtime are included. Scope and file hashes are in
[upstreams.json](manifests/upstreams.json). Optional fonts have separate
[OFL notices](fonts/README.md).

Whiteboard arrowheads, brush connectors and additional hand-drawn shapes port
[dim0](dim0/README.md)'s pinned [canvas-harness](canvas-harness/README.md) geometry
under MIT. Source references and parity fixture generation are retained.
The Markdown editor is implemented in `internal/editor` and has no vendored
editor component or TeX engine.

The ChatGPT connection follows OpenAI's public Sign in with ChatGPT protocol.
It uses the official sign-in mark under separate brand terms, without the
DevKit's noncommercial application code. Protocol references, asset provenance
and OIDC dependency notices are in [chatgpt/](chatgpt/README.md).

The Space theme algorithms and theme editor follow Cra, under the MIT License,
Copyright (c) 2026 Victor Kildahl. Their implementation lives in
`internal/space/theme.go` and `internal/app/spaceeditor.go`. The space icon
picker (`internal/app/spaceicons.go`) follows Cra's, and its emoji table
(`internal/app/emojidata.go`) is generated from Cra's emoji catalog, which Cra
makes from Unicode's emoji-test.txt.
The sidebar's favorites (`internal/app/favorites.go`), its list dragging
(`internal/app/treedrag.go`), moving rows to another space through its
icon (`internal/app/crossspace.go`) and the paging between spaces
(`internal/app/spaceswitch.go`) port Cra's FavoritesGridView,
SpaceListView and SpacePagerView / PagedGradientView, with their
measurements of Arc.

The split layout, pane toolbar, divider behavior and segmented group row
(`internal/app/split.go`, `splitview.go`) follow Cra's SplitPaneLayout,
SplitDraggerHandleView, PaneToolbarView and split sidebar interaction.
The software update banners and toast
(`internal/app/updateview.go`, `internal/update`) port Cra's UpdateBanner,
UpdateNotice and ShinyToast, with their measurements of Arc.
The full MIT notice is in `cra/LICENSE`.

[Cra source](https://github.com/VictorKildahl/cra)

The image figures and missing-image recovery cards (`internal/editor/images.go`)
and formula presentation (`internal/editor/math.go`) follow Textus's image view,
missing-image cards, unboxed display math, source panel and live preview design,
under the MIT License,
Copyright (c) 2026 CatVinci Studio. They are implemented with native Go drawing
and controls. Inline math, clipboard formats, link popovers, image resizing,
bracket pairing, footnotes and reading controls also use Textus as a behavior
reference, implemented against FreeFolio's document model inherited from ArcMD.
The MIT notice is in `textus/LICENSE`.

[Textus source](https://github.com/CatVinci-Studio/Textus)

The hand-drawn text annotations (`internal/editor/annotate.go`) port Opensource
UI's AnnotatedText, under the MIT License, Copyright (c) 2026 Bidyut Kundu.
Its SVG paths are kept; its turbulence filter is replaced by a seeded
displacement of the flattened strokes, drawn natively. The MIT notice is in
`opensourceui/LICENSE`.

[Opensource UI source](https://github.com/bidyut10/opensourceui)

Formula presentation was checked against Textus commit
`21dc743b84c5c8f518cfdc95c9654fe31b61507e` (its math preview plugin and editor CSS).
The native renderer embeds the unmodified `KaTeX_Main-Regular.ttf`,
`KaTeX_Math-Italic.ttf`, `KaTeX_Main-Bold.ttf`, `KaTeX_Math-BoldItalic.ttf`,
`KaTeX_AMS-Regular.ttf` and `KaTeX_Size1-Regular.ttf`
faces from KaTeX commit
`9b2280dee4acb4da7d866dbaccad120b00949c27` in `internal/editor/fonts/`.
These fonts are under the SIL Open Font License 1.1, with copyright and reserved
font names retained in `katex/OFL.txt` and in the font metadata. KaTeX's upstream
MIT notice is also retained in `katex/LICENSE`; its JavaScript renderer is not
included. Formula parsing and layout remain in FreeFolio's `internal/tex`
package, inherited from ArcMD.

[KaTeX source](https://github.com/KaTeX/KaTeX)

Interface icons are Solar Icons by 480 Design
([Figma community file](https://www.figma.com/community/file/1166831539721848736)),
under the Creative Commons Attribution 4.0 International License, as packaged by
Hakim Saoudi's [solar-icons](https://github.com/saoudi-h/solar-icons) (MIT) at
`ab241e1bf578dcfe45b0197aee59bd9a08b5fe68`. `tools/solaricons` verifies the pinned
archive, keeps the whole set under `.local/upstream/` for later additions, and
generates `internal/solar/icons_gen.go` from `internal/solar/manifest.txt`; black
is replaced by `currentColor`, otherwise the shapes are unchanged. The credit is
shown in Settings → About. Both notices are in `solar-icons/`.

A few selected glyphs (headings, sigma, wrap, sequence, sidebar open/close actions,
split columns, whiteboard and mind-map layouts, and five space symbols) use Lucide, under the
ISC License, drawn at Solar's 1.5 stroke; attribution appears in
`internal/app/icons.go`. Space symbols keep their stored Lucide 1.70.0 names in
`internal/app/spacesymbols.go`.

The Q&A thinking indicator (`internal/app/qaloader.go`, `internal/app/qabot.go`)
ports the `ring-resize`, `bars-scale-fade`, and `3-dots-fade` loaders from
[svg-spinners](https://github.com/n3r4zzurr0/svg-spinners/tree/abfa05c49acf005b8b1e0ef8eb25a67a7057eb20),
Copyright (c) Utkarsh Verma, MIT. They are implemented in native Go using MyGo
vector paths and rounded rectangles, with no JavaScript, bitmaps, or webview at
runtime. The full notice is in `svg-spinners/LICENSE`; source and port details
are in `svg-spinners/README.md`.

The Q&A Markdown stream ports Lobe UI's `StreamingPlayground` and LobeHub
Streamdown's balanced smoother and per-character fade into native Go.
Pinned source links, adaptation details and both MIT notices are in
`lobe-streaming/`.

The Q&A inline source chips, supporting claim highlights, gliding preview
card and collapsible stacked-monogram sources list (`internal/app/qacitations.go`,
`internal/app/qamarkdown.go`, `internal/app/qamarkdownview.go`,
`internal/app/qaview.go`) port Kokonut UI's `ai-citations` component into
native Go, under the MIT License, Copyright (c) 2025 kokonutUI. The full
MIT notice is in `kokonutui/LICENSE`.

[Kokonut UI source](https://github.com/kokonut-labs/kokonutui)

## FreeFolio 上游基线与依赖清单

FreeFolio 基于上游 [Ciao1019/ArcMD](https://github.com/Ciao1019/ArcMD)（MIT License，提交 `27322d387268751932624ef83a7c580cb0b068d5`，标签 `v0.2.1`）持续演进，所有既有第三方声明、许可正文与署名保持完整保留。

- 上游来源与提交摘要登记在 [upstreams.json](manifests/upstreams.json)；
- Go 模块直接与传递依赖、哈希与许可登记在 [go-mod.json](manifests/go-mod.json)；
- 当 `go.mod` 或 `go.sum` 变更时，需运行 `python -X utf8 tools/update_go_inventory.py` 重新核对依赖并同步更新清单。

FreeFolio additionally adopts selected fixes and native features from ArcMD
`5b2a59ae6ac5bc06009a70ab2a26a1c625593d08` (v0.2.4): editor input,
HTML comment preservation, document and image lifecycle, attachment folders,
sidebar multi-selection, document mind maps, Mermaid viewing and equation tags.
The original MIT notice remains in `LICENSE`. The selected scope is recorded in
`manifests/upstreams.json`; this is not a wholesale replacement of the baseline.
Editor parity with ArcMD `3bb4a3342b3f5ffe8cf65898b6bbd2a8f3f85376` (v0.2.5)
adds keyboard keys, live inline HTML tags, wrapped and crisp formulas,
content-sized tables, literal copying and the autosave switch, under the same
MIT notice.
From ArcMD `3c94584def6aaa5e6406ae2e30dd76c2990cb165` (v0.2.8), FreeFolio ports
the inline menu paste fixes, mind map list ordinals, the block handle gutter,
continuous whiteboard freedraw, vertical caret movement, the macOS mind map
shortcut, whole-block whiteboard and picture deletion, the failed-picture
placeholder menu, the KDE Wayland client window controls and the PDF reader
(`internal/pdfdoc`, `internal/editor/pdfview.go`), system proxy detection
(`internal/sysproxy`), document import by drag and drop, full-width pages and
the HTML export's code highlighting and Mermaid SVG (`internal/mermaid/svg.go`),
under the same MIT notice. The KDE window frame calls GTK at run time through
[purego](https://github.com/ebitengine/purego) (Apache-2.0), recorded in
`manifests/go-mod.json`.

The WebDAV/S3 transport, Windows DPAPI credential protection and PBKDF2/AES-GCM
content encryption in `internal/cloudsync` reuse BIGFA's implementation from
[FreeType](https://github.com/OUBIGFA/FreeType) at
`6cc7a6713c56e229b5bc0dbdb826282362d57195`. These are maintainer-authored Go files,
adapted for FreeFolio's per-space synchronization, conditional writes, conflict
copies, credential separation and cancellation. Source file hashes are recorded
in `manifests/upstreams.json`. No FreeType input engine, dictionary, language
model, or GPL reference implementation is included. Synchronization uses the Go
standard library and the existing `golang.org/x/sys` dependency; it does not
include ArcMD's WASM runtime or bundled Cloud Sync plugin.

Cloud sync's connection idle timeout in `internal/cloudsync/timeout.go` adapts
[rclone](https://github.com/rclone/rclone)'s `fs/fshttp/dialer.go` at
`e982ff36668f5130d94b4f70409babb3d964df42` (v1.76.0), under the MIT License.
The full notice is in `rclone/LICENSE`, with source evidence in
`manifests/upstreams.json`. Its WebDAV property handling, cancellation checks and
bisync no-change result also informed this repair. Remote inventory now adapts
the bounded directory walking strategy in `fs/walk/walk.go` and recursive S3
listing in `backend/s3/s3.go` from the same pinned revision. The adaptation uses
four WebDAV workers with shared cancellation and S3 pagination without a delimiter;
FreeFolio's path, size, duplicate and completeness checks remain mandatory. FreeFolio retains its own guarded
sync engine; no rclone executable, backend registry or module dependency is bundled.

File names and wiki targets use the reversible `EncodePipe` mapping from
[rclone's encoder](https://github.com/rclone/rclone/blob/e982ff36668f5130d94b4f70409babb3d964df42/lib/encoder/encoder.go)
at the same revision. The adaptation in `internal/vault/vault.go` quotes
literal fullwidth bars and the quote character. Other filename rules stay local.

OneBot's `read/edit/write/patch` tools port the MIT OpenCode implementation at
`85951cb08614dfe6443905552cae49d59d2d6615`. The exact matching and patch parser are
in `internal/fileedit`; provider-independent tool adapters are in
`internal/agent/edit.go`. See [source mapping, compatibility fixtures and host
adaptations](opencode/README.md) and [the MIT notice](opencode/LICENSE).

The whiteboard AI workflow (`internal/whiteboard/ai*.go`, `canvas.go`,
`internal/editor/board_ai*.go`) ports LiteGraph's graph rules, the core of
ComfyUI, from the MIT [Comfy-Org/litegraph.js](https://github.com/Comfy-Org/litegraph.js)
at `ea0e1a85c612454540152aa56b0d1e104738e6dc`: typed slots, one link per
input, free-slot search, widget inputs disabled while linked, spline links and
link drag and drop. See [the port mapping](litegraph/README.md) and [the MIT
notice](litegraph/LICENSE). Its node bar and per-node result history follow
the design of [Vibe-Workflow](https://github.com/SamurAIGPT/Vibe-Workflow)
(MIT) at `121bde4ef0499ea000be98bdeaf1b244b928a8f3`. Board-aware OneBot
tools follow Dim0's described design; the scheduler's cascading cancellation
follows Azure/go-workflow's description. Apart from the LiteGraph port, no code of these projects, nor of the
GPL, AGPL or commercially restricted projects named in the research report
(ComfyUI, NodeTool, Jaaz, Refly, tldraw), is included. JSON Canvas import and
export implement the open [JSON Canvas 1.0](https://jsoncanvas.org) format
(MIT). Image and video generation call OpenAI's Images, Videos and Responses
APIs and Google's Gemini, Imagen and Veo APIs directly from their public
documentation, with the request conventions OpenAI-compatible gateways such as
new-api and LiteLLM accept; no SDK or gateway code is bundled.

Optional local audio/video weights and the externally installed ComfyUI-QwenTTS plugin are recorded in [media-resources.json](manifests/media-resources.json). They are downloaded only on request and are not bundled. The pinned GPL-3.0 plugin remains a separate ComfyUI component with its upstream license.

Optional undistilled Z-Image weights (INT8 ConvRot, BF16 and GGUF Q8_0), companion encoders/VAE and the pinned Apache-2.0 ComfyUI-GGUF component are recorded in [z-image.json](manifests/z-image.json). They are downloaded only on request and are not bundled.

Native word boundaries use [Unicode ICU word data](icu-word-data/README.md).
The editor design comparison with Incipit resulted in independent MIT
implementations, not inclusion of its AGPL editor source. The precise adoption
scope is recorded in [editor upgrade](../docs/editor-upgrade.md).


Ming-Image 0.2 Design and Ming-Image 0.1 Design-Layer (MIT), and
Qwen-Image-Layered (Apache-2.0), are optional local design resources.
Weights remain external; no ComfyUI implementation code is bundled.
Pinned model/encoder/VAE downloads, hashes and protocol workflow references
are recorded in [design-models.json](manifests/design-models.json).

MOSS-TTS-Nano optional CPU speech uses [OpenMOSS ONNX inference](moss-tts/README.md) and a [SentencePiece-compatible text frontend](sentencepiece/README.md), under Apache-2.0. Unlimited-SVG uses an [optional MIT ComfyUI component](unlimited-svg/README.md) with strict incomplete-output rejection. Pinned resource records are in [moss-svg.json](manifests/moss-svg.json).

## Browser clipper and December editor updates

The browser companion in `extensions/web-clipper` is adapted from
[Ciao1019/arcmd-clipper](https://github.com/Ciao1019/arcmd-clipper)
commit `0649b830b65470c0016ed06299eb394524f65f31`, MIT, copyright Ciao1019.
Its original notice is retained in `extensions/web-clipper/LICENSE`.
Readability (Apache-2.0), Turndown (MIT), and Domino (BSD-2-Clause) notices
are retained in that extension's `licenses/` and included in its built package.
Locked dependency versions and integrity hashes are in its package lock.

ArcMD `ebc4d5bb5b19a6b6547c72d3ee7e8805bddfe5bb` supplies selected
editor/search/TeX/export/clipper behavior and code, adapted under the existing
MIT notice. The added AMS and Size1 font files are the unmodified upstream
copies with their original KaTeX names; the OFL notice remains applicable.
Nowen is a behavior reference only: no Nowen GPL source or tests are included.

[EdgeEver](edgeever/README.md) is also a behavior reference only. Navigation,
publishing copies, import adapters and workspace backup workflows are independent
FreeFolio implementations; no EdgeEver AGPL code, tests or assets are included.

Optional local audio transcription uses [sherpa-onnx and four pinned ONNX model exports](asr/README.md). The runtime and model files are downloaded on request, with licenses and SHA-256 records retained separately from FreeFolio's MIT code.

Optional [Hunyuan3D 2.1 geometry](hunyuan3d/README.md) weights use Tencent's
Community License and remain external to the installer. The cloud workflow uses
the documented TokenHub Hy3D 3.6 API. Native GLB preview uses qmuntal/gltf
(BSD-2-Clause) and fauxgl (MIT); licenses are retained in `hunyuan3d/` and locked
versions are recorded in the Go inventory.

Optional [TRELLIS.2 and Pixal3D](trellis2/README.md) weights (MIT) run through
ComfyUI core nodes. Their shared image encoder is under Meta's DINOv3 License;
all weights remain external to the installer.

Whiteboard AI node-graph UX (arrowless semantic Bezier links, flowing pulses,
port-click quick-connect spawning, downstream stale tracking, downstream runs,
A/B node branching, multi-select node toolbar, canvas node list, and barycenter
auto-layout) and OneBot Agent UX (queued follow-ups, slash commands, `@`
mentions, plan-only mode, whiteboard step locate, collapsible long prompts, and
pinned/all-space history) adapt patterns from
[OpenTV](https://github.com/nexu-io/opentv) at commit
`c8e0ce89b9105e8127dc40aee9dccb81e7f47744`, under the
[Apache License 2.0](opentv/LICENSE) with its [NOTICE](opentv/NOTICE) and
[adaptation mapping](opentv/README.md) preserved. All implementations are native
Go + MyGo without React, Electron, Node.js, or hosted billing/telemetry code.

The PDF editor adapts [PdfCraft](https://github.com/storytold/pdfcraft/tree/92416ca2cb69c30cc5149f2a11bb012e9939d75e)
under its [MIT license](pdfcraft/LICENSE-MIT). `internal/pdfedit/annotations.go`
adapts the annotation dictionaries and appearance streams in
`crates/annot/src/create.rs` and `appearance.rs`. `internal/pdfedit/organize.go`
adapts page-tree rebuilding, moves and reversal from `crates/organize/src/lib.rs`.
FreeFolio uses Go, pdfcpu and the native MyGo reader.

The December 18 editor, card, comment, diagram, math and media adaptations use the existing ArcMD MIT license. The [review](../references/upstream-review-2026-12-18.md) identifies the revision and features. OneBot also adapts [OpenCode reasoning variants](opencode/README.md#reasoning-options) under the existing MIT notice.
