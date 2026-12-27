// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import i18n from 'i18next';
import { initReactI18next } from 'react-i18next';
import en from './en.json';

// All texts of the interface come from language files (NFR-007). English is
// part of the main bundle and the fallback; every other language is a file
// here that is fetched when it is chosen (D-350).
export const resources = { en: { translation: en } } as const;

// names lists the languages under their own name.
const names: Record<string, string> = {
  en: 'English',
  de: 'Deutsch',
  pl: 'Polski',
  cs: 'Čeština',
  sk: 'Slovenčina',
  hu: 'Magyar',
  fr: 'Français',
  it: 'Italiano',
  es: 'Español',
};

type Load = () => Promise<unknown>;
const files = import.meta.glob(['./*.json', '!./en.json'], { import: 'default' });
const loaders: Record<string, Load> = Object.fromEntries(
  Object.entries(files).map(([path, load]) => [path.slice(2, -'.json'.length), load]),
);

export type LanguageOption = { code: string; name: string };

// languages are the ones with a language file, English first.
export const languages: LanguageOption[] = Object.entries(names)
  .filter(([code]) => code === 'en' || code in loaders)
  .map(([code, name]) => ({ code, name }));

// matchLanguage picks the first wanted language there is, by its primary
// tag ("de-AT" is de), else English (D-317).
export function matchLanguage(
  wanted: readonly string[],
  available: readonly string[] = languages.map((l) => l.code),
): string {
  for (const w of wanted) {
    const code = w.toLowerCase().split('-')[0] ?? '';
    if (available.includes(code)) return code;
  }
  return 'en';
}

export const browserLanguage = () => matchLanguage(navigator.languages);

// The document tells its language to screen readers and the browser.
i18n.on('languageChanged', (lng) => {
  document.documentElement.lang = lng;
});

let latest = 0;

// switchLanguage fetches the language file, then switches without a reload
// (D-346). If the file cannot be fetched, the old language stays and the
// answer is false. Of two quick switches the later one wins.
export async function switchLanguage(
  lng: string,
  load: Record<string, Load> = loaders,
): Promise<boolean> {
  const mine = ++latest;
  if (!i18n.hasResourceBundle(lng, 'translation')) {
    const file = load[lng];
    if (!file) return false;
    try {
      i18n.addResourceBundle(lng, 'translation', await file());
    } catch {
      return false;
    }
  }
  if (mine === latest) await i18n.changeLanguage(lng);
  return true;
}

export function initI18n(lng = 'en', extra?: Record<string, { translation: object }>) {
  void i18n.use(initReactI18next).init({
    resources: { ...resources, ...extra },
    lng,
    fallbackLng: 'en',
    interpolation: { escapeValue: false }, // React escapes
    returnNull: false,
  });
  return i18n;
}

export default i18n;
