# Paw interface icons

The catalog in `cmd/generate-icons` uses [Lucide](https://github.com/lucide-icons/lucide) SVGs from release `1.54.0` by default.
For original Paw artwork, set `custom: true` and place the SVG in `assets/icons/<name>.svg`. Both sources use the same 24 × 24 view box and `currentColor` stroke. Rendering preserves the paths.

Set `browser: true` to share the configured light and dark PNGs with `browser-extension/public/icons/ui/`. Other variants stay in the GUI.

Full generation also copies the existing `paw.png` vault marks unchanged to the extension. Application branding is maintained separately.

- PNG: 64 x 64 pixels, 8-bit RGBA, transparent background.
- Renderer: [resvg](https://github.com/linebender/resvg) 0.48.1 with geometric precision.
- Lossless PNG optimization: oxipng 10.2.1.
- Light stroke: #565656.
- Dark stroke: #F3F3F3.
- Active stroke: #0B8FF3.
- Danger stroke: #E5484D.
- Success stroke: #22C55E.

Run `mise run generate-icons` or `go run ./cmd/generate-icons` from the repository root. Full generation accepts `--version TAG` and updates [LICENSE](LICENSE) and the extension’s `THIRD_PARTY_LICENSES` with the complete Lucide notices.

Run `mise run generate-icons -- globe terminal` for selected icons. This uses the pinned release and leaves unrelated icons, this README and licenses unchanged. Use `--output-dir PATH` to write only the GUI layout under that directory. Commit generated assets with catalog changes.
