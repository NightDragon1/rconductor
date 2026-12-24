// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Prints the modules of the shipped UI for make shipped (scripts/shipped.sh),
// one path per line: what tree shaking leaves in the JavaScript, and the
// packages a stylesheet imports (Tailwind inlines them, the bundler does not
// name them). Builds with vite.config.ts like scripts/web-build.sh, but
// writes no UI. Run in web/ after npm ci:
//   node scripts/bundled-modules.ts
import { globSync, readFileSync } from 'node:fs';
import { build } from 'vite';

const result = await build({
  configFile: 'vite.config.ts',
  logLevel: 'error',
  build: { write: false },
});
if (!('output' in result)) throw new Error('vite build gave no single output');

const modules = new Set<string>();
for (const chunk of result.output) {
  if (chunk.type !== 'chunk') continue;
  for (const [id, module] of Object.entries(chunk.modules)) {
    if (module.renderedLength > 0) modules.add(id.replaceAll('\0', ''));
  }
}
for (const file of globSync('src/**/*.css')) {
  for (const [, name] of readFileSync(file, 'utf8').matchAll(
    /@import\s+['"]([^'"./][^'"]*)['"]/g,
  )) {
    modules.add(`node_modules/${name}`);
  }
}
console.log([...modules].join('\n'));
