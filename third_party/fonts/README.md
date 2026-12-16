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

# Bundled private UI font subsets

The default UI font stack embeds subsetted static TTF files under
`internal/chrome/fonts/` (prepared by `tools/prepare_ui_fonts.py`, registered as
private in-process faces and tracked in `references/repository-exceptions.json`).
All three families are licensed under OFL-1.1 (copies embedded beside the TTFs
in `internal/chrome/fonts/*-OFL.txt`):

| Font | Role | Weights | Notes |
| --- | --- | --- | --- |
| Google Sans Code | UI digits (`0-9`) | Regular, Medium, SemiBold | Subset to ASCII digits for tabular numeric clarity |
| Google Sans | UI Latin & punctuation | Regular, Medium, SemiBold | Subset to Latin/punctuation excluding digits; `prepare_ui_fonts.py` repairs the missing `STAT` `wght=600.0` axis value in upstream `GoogleSans-SemiBold.ttf` so Windows DirectWrite does not synthesize bold |
| Noto Sans SC | UI Simplified Chinese | Regular, Medium, SemiBold | Subset to GB2312, CJK punctuation, and UI catalog characters |
