// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { TFunction } from 'i18next';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n, { initI18n } from '@/i18n';
import { reasonText } from './admin';
import { detailText } from './problem';

const t = ((...args: Parameters<typeof i18n.t>) => i18n.t(...args)) as TFunction;

// NFR-007: a refusal shows the text of its code in the chosen language.
describe('the text of a code', () => {
  beforeAll(async () => {
    initI18n('en', {
      de: { translation: { error: { list: { name_length: 'Höchstens {{max}} Zeichen.' } } } },
    });
    await i18n.changeLanguage('de');
  });
  const tooLong = {
    reason: 'invalid',
    code: 'list.name_length',
    params: { max: 64 },
    detail: 'a name has 1 to 64 characters',
  };

  it('shows the text of the code with its values', () => {
    expect(detailText(t, tooLong)).toBe('Höchstens 64 Zeichen.');
    expect(reasonText(t, tooLong)).toBe('Höchstens 64 Zeichen.');
  });

  it('shows the English detail for an unknown code and without one', () => {
    for (const code of ['later.release', 'list', undefined])
      expect(reasonText(t, { reason: 'invalid', code, detail: ' the English text ' })).toBe(
        'the English text',
      );
    expect(detailText(t, undefined)).toBe('');
  });

  it('keeps the fixed text of another reason for an unknown code', () => {
    expect(reasonText(t, { reason: 'forbidden', code: 'later.release', detail: 'server 42' })).toBe(
      'Not allowed for this user',
    );
  });

  // User data in the values stays text (SEC-006).
  it('does not read a value as a template', () => {
    const refusal = { code: 'list.command_twice', params: { command: '$t(app.title) {{max}}' } };
    expect(detailText(t, refusal)).toContain('“$t(app.title) {{max}}”');
  });
});
