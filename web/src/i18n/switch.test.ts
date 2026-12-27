// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { beforeEach, describe, expect, it } from 'vitest';
import i18n, { initI18n, matchLanguage, switchLanguage } from '@/i18n';

const file = (submit: string) => () => Promise.resolve({ login: { submit } });

beforeEach(async () => {
  initI18n('en');
  for (const l of ['de', 'fr']) i18n.removeResourceBundle(l, 'translation');
  await i18n.changeLanguage('en');
});

// D-317: the first language of the browser the panel knows, else English.
describe('matchLanguage', () => {
  const available = ['en', 'de', 'pl'];
  it('takes the primary tag of the first known language', () => {
    expect(matchLanguage(['de-AT', 'pl'], available)).toBe('de');
    expect(matchLanguage(['nl', 'PL-pl', 'de'], available)).toBe('pl');
  });
  it('is English without a known one', () => {
    expect(matchLanguage(['nl', 'ja'], available)).toBe('en');
    expect(matchLanguage([], available)).toBe('en');
  });
});

// NFR-007, D-346: a switch works at run time; a file that cannot be
// fetched leaves the old language.
describe('switchLanguage', () => {
  it('fetches the file, switches and names the language of the page', async () => {
    expect(await switchLanguage('de', { de: file('Anmelden') })).toBe(true);
    expect(i18n.t('login.submit')).toBe('Anmelden');
    expect(document.documentElement.lang).toBe('de');
  });

  it('shows English for a text the file lacks', async () => {
    await switchLanguage('de', { de: file('Anmelden') });
    expect(i18n.t('login.codeTitle')).toBe('Enter the code');
  });

  it('keeps the old language when the file cannot be fetched', async () => {
    await switchLanguage('de', { de: file('Anmelden') });
    const broken = () => Promise.reject(new Error('offline'));
    expect(await switchLanguage('fr', { fr: broken })).toBe(false);
    expect(await switchLanguage('nl', {})).toBe(false);
    expect(i18n.t('login.submit')).toBe('Anmelden');
    expect(document.documentElement.lang).toBe('de');
  });

  it('lets the later of two quick switches win', async () => {
    let release: (v: unknown) => void = () => undefined;
    const slow = switchLanguage('fr', { fr: () => new Promise((r) => (release = r)) });
    await switchLanguage('de', { de: file('Anmelden') });
    release({ login: { submit: 'Se connecter' } });
    await slow;
    expect(i18n.language).toBe('de');
  });
});
