# Paw Lucide icon assets

These PNGs are generated from official [Lucide Icons](https://github.com/lucide-icons/lucide) SVGs at release `1.54.0`. The SVG path geometry is preserved; only the stroke color is changed before rendering.

- PNG: 64 x 64 pixels, 8-bit RGBA, transparent background.
- Renderer: [resvg](https://github.com/linebender/resvg) 0.48.1 with geometric precision.
- Lossless PNG optimization: oxipng 10.2.1.
- Light stroke: #565656.
- Dark stroke: #F3F3F3.
- Active stroke: #0B8FF3.
- Danger stroke: #E5484D.
Regenerate all configured icons from the repository root with `mise run generate-icons` or `go run ./cmd/generate-icons`.

Regenerate selected icons with `mise run generate-icons -- globe terminal` or `go run ./cmd/generate-icons -- globe terminal`. Full generation accepts `--version TAG`; selective generation always uses the pinned Lucide release and leaves unrelated icons, this README and the license unchanged.

The Lucide license and copyright notices are preserved in [LICENSE](LICENSE).
