// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { readFileSync } from 'node:fs';
import { fileURLToPath, URL } from 'node:url';
import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import license from 'rollup-plugin-license';
import { defineConfig } from 'vitest/config';
import { pseudo } from './src/test/pseudo';

// In the mode language every text is marked and the tests reach i18next, to
// switch the language of an open page (NFR-023); only the E2E tests of the
// languages build it, see playwright.config.ts.
const testLanguage = {
  name: 'test-language',
  enforce: 'pre' as const,
  transform(code: string, id: string) {
    if (id.endsWith('/i18n/index.ts'))
      return `${code}\nObject.assign(globalThis, { rcdTestI18n: i18n });\n`;
    return id.endsWith('/i18n/en.json') ? JSON.stringify(pseudo(JSON.parse(code))) : undefined;
  },
};

// The font comes in through the stylesheet, where the license plugin does not
// see it (D-418); the build fails without its license text.
const fontDir = new URL('./node_modules/@fontsource/ibm-plex-mono/', import.meta.url);
const fontFile = (name: string) => readFileSync(new URL(name, fontDir), 'utf8');
const font = {
  ...(JSON.parse(fontFile('package.json')) as { name: string; version: string; license: string }),
  licenseText: fontFile('LICENSE'),
};

// Licenses of the bundled dependencies (NFR-021): one text file next to the
// UI, which the image also copies to /licenses.
const thirdParty = license({
  thirdParty: {
    includePrivate: false,
    output: {
      file: fileURLToPath(
        new URL('../internal/webui/dist/third-party-licenses.txt', import.meta.url),
      ),
      template: (deps) =>
        [...deps, font]
          .sort((a, b) => ((a.name ?? '') < (b.name ?? '') ? -1 : 1))
          .map((d) => `== ${d.name} ${d.version} (${d.license})\n${d.licenseText ?? ''}\n`)
          .join('\n'),
    },
  },
});

export default defineConfig(({ mode }) => ({
  plugins: [react(), tailwindcss(), thirdParty, ...(mode === 'language' ? [testLanguage] : [])],
  // Relative asset URLs; the panel sets <base href> from RCD_BASE_PATH.
  base: './',
  // No lookup of .env or postcss files beside this config: what the build
  // reads is fixed here (PRJ-005).
  envDir: false,
  css: { postcss: {} },
  resolve: {
    alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
  },
  build: {
    // Embedded into the panel binary by internal/webui.
    outDir: '../internal/webui/dist',
    emptyOutDir: true,
    // No inline scripts or data URLs for modules (SEC-009).
    assetsInlineLimit: 0,
    modulePreload: { polyfill: false },
  },
  server: {
    proxy: {
      '/api': { target: 'http://localhost:8080', ws: true },
    },
  },
  test: {
    environment: 'jsdom',
    include: ['src/**/*.test.{ts,tsx}'],
    setupFiles: ['src/test/setup.ts'],
  },
}));
