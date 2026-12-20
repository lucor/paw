# Paw browser extension

This directory contains Paw's browser extension for Chrome, Chromium, and
Firefox. It uses vanilla TypeScript and WXT. Development, build, verification,
and packaging workflows are managed through Paw's repository-root mise
configuration.

Run `mise run generate-icons` from the Paw repository root to refresh the GUI
and extension interface icons. The [icon catalog](../cmd/generate-icons/main.go)
marks shared icons with `browser: true`. It uses pinned Lucide SVGs by default
and loads original Paw artwork from `assets/icons/<name>.svg` for custom icons.
To refresh selected icons in both interfaces, run
`mise run generate-icons -- globe vault`.

Commit the generated light and dark PNGs in `public/icons/ui/`. Full generation
also copies the existing Paw vault mark unchanged and writes the complete
Lucide license to `public/THIRD_PARTY_LICENSES`, included in extension packages
and the Firefox source archive. The numbered application icons in
`public/icons/` are maintained separately.
