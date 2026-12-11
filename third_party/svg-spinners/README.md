# SVG Spinners: native Go + MyGo loaders

Source: [n3r4zzurr0/svg-spinners](https://github.com/n3r4zzurr0/svg-spinners/tree/abfa05c49acf005b8b1e0ef8eb25a67a7057eb20),
commit `abfa05c49acf005b8b1e0ef8eb25a67a7057eb20`, MIT © Utkarsh Verma.

`internal/app/qaloader.go` and `internal/app/qabot.go` port three minimalist
geometric loaders into native Go + MyGo vector primitives for OneBot's live
status and running step indicators:

- **Ring Resize** (`svg-css/ring-resize.svg`): variable-arc circular ring
  rotating over `2.0s` while sweeping its stroke dash over `1.5s` ease-in-out
  (`0% -> 47.5% -> 95%`), rendered natively with `ui.Path` + `ui.RoundCap`.
- **Bars Scale Fade** (`svg-css/bars-scale-fade.svg`): three rounded vertical
  bars pulsing height (`1.0 -> 0.56`) and opacity (`1.0 -> 0.22`) over `0.8s`,
  staggered by `0.15s`.
- **3 Dots Fade** (`svg-css/3-dots-fade.svg`): three horizontal dots fading
  opacity (`1.0 -> 0.22`) over `0.8s`, staggered by `0.15s`, with no vertical
  bounce.

All three loaders inherit FreeFolio's active light/dark theme color, support
semantic phase selection, click/keyboard cycling with 180 ms crossfades,
deterministic reduced-motion frames, and automatic frame pause when hidden or
clipped. No JavaScript, bitmaps, or webview are used.
