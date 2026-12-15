# Paw browser extension

This directory contains Paw's browser extension for Chrome, Chromium, and
Firefox. It uses vanilla TypeScript and WXT. Development, build, verification,
and packaging workflows are managed through Paw's repository-root mise
configuration.

The themed login fallback and website action icons are copied from
`internal/ui/assets/icons/` by running `mise run sync-extension-icons` from the
Paw repository root. Keep the synchronized assets in `public/icons/lucide/`
committed. The same task copies
the complete canonical Lucide license to `public/THIRD_PARTY_LICENSES`, which is
included at the root of distributed extension packages and in the Firefox
source archive.
