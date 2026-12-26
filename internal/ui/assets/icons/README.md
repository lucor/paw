# Paw interface icons

Icons use [Lucide](https://github.com/lucide-icons/lucide) SVGs from release `1.54.0` by default. Custom Paw artwork lives in `assets/icons`. Rendering preserves the SVG paths and changes the stroke color for each variant.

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
