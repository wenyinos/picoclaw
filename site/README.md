# PicoClaw documentation site

This directory contains the Docusaurus source for the documentation site published at
[`https://wenyinos.github.io/picoclaw/`](https://wenyinos.github.io/picoclaw/).

The site documents the `wenyinos/picoclaw` fork at release `0.8.20`. It started from the
MIT-licensed upstream documentation site at
[`sipeed/picoclaw_docs`](https://github.com/sipeed/picoclaw_docs) and keeps English and
Simplified Chinese only. The Dashboard UI is localized separately in five languages
(English, Simplified Chinese, Brazilian Portuguese, Bengali and Czech); do not add those
UI locales to the documentation site.

## Local development

```bash
npm ci
npm start          # English
npm run start:zh   # Simplified Chinese
```

Docusaurus serves one locale at a time in development. The production build contains both.

## Build

```bash
npm run build
```

The static output is written to `site/build/` and deployed by the root
`.github/workflows/pages.yml` workflow on every push to `main` that changes `site/**`.

## Content rules

- English pages live in `docs/`; Chinese translations live in
  `i18n/zh-Hans/docusaurus-plugin-content-docs/current/`.
- Every published page must describe the current `0.8.20` code: configuration schema
  version 3, `channel_list`, SQLite memory schema v4, the explicit migration/repair
  paths, and the opt-in voice pipeline. Do not keep old `version: 2`, `channels`, or
  v1/v2 migration instructions.
- Memory pages are the source of truth for the governed memory subsystem: domains,
  forget ledger, cleanup receipts, recovery gate, egress gate and the 0.7.26 upgrade
  wizard.
- The site is deployed under the `/picoclaw/` base path. Use Docusaurus links and static
  asset paths compatible with `baseUrl`.

## Attribution

Documentation is derived from the MIT-licensed PicoClaw project. The upstream project is
[`sipeed/picoclaw`](https://github.com/sipeed/picoclaw).
