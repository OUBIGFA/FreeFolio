# Optional document and whiteboard fonts

Fonts are downloaded only when selected. The repository and installer bundle no
document or whiteboard fonts; KaTeX math faces are listed separately.

| Font | Fixed source | License | Verification |
| --- | --- | --- | --- |
| LXGW WenKai Regular and Medium | [v1.530](https://github.com/lxgw/LxgwWenKai/releases/tag/v1.530) | [OFL-1.1 and notices](LXGW-WenKai-OFL.txt) | Size and SHA-256 in `internal/fontlibrary/download.go`; both release files verified locally. |
| Zhuque Fangsong | [v0.212](https://github.com/TrionesType/zhuque/releases/tag/v0.212) | [OFL-1.1](Zhuque-Fangsong-OFL.txt) | Selected TTF inside the ZIP; no arbitrary archive extraction. |
| Xiaolai | Quiet.md `dfdf6da369eb0432a7f6c9024ca4f5c7605de4da`, Excalidraw `3a317b5` | [OFL-1.1 and notices](../whiteboard/OFL.txt) | Compressed-byte hash and bounded expansion; existing board provenance applies. |
| Virgil, Cascadia, Excalifont, Nunito, Lilita One, Assistant | Same pinned Quiet.md source | [OFL-1.1 and notices](../whiteboard/OFL.txt) | Fixed sizes and SHA-256 in `internal/fontlibrary/download.go`; all TTF files verified locally. |
| Comic Shanns | Same pinned Quiet.md source | [MIT and notices](../whiteboard/LICENSE-ComicShanns.txt) | Fixed size and SHA-256; verified locally. |

Files stay unmodified. Family names remain those supplied by their authors.
Publisher licenses accompany FreeFolio under `third_party/`.
Whiteboard downloads install unmodified, decompressed TTFs into the current
user's system font directory so other applications can use them as well.
