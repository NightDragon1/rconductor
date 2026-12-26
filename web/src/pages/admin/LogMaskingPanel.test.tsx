// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { renderPage, setLanguage, unmarked } from '@/test/render';
import { LogMaskingPanel } from './LogMaskingPanel';

const key = ['settings', 'log-masking'];
const masking = {
  enabled: true,
  text_count: 0,
  max_texts: 50,
  max_text_chars: 256,
  budget_ms: 250,
  version: '1',
};

describe('log masking form (UI-022, FB-14)', () => {
  // The limits are required, the texts are not; the form explains the *.
  it('marks the required fields', async () => {
    setLanguage('en');
    await renderPage(LogMaskingPanel, [[key, masking]]);
    const panel = screen.getByRole('region', { name: 'Log masking' });
    for (const name of ['Most texts', 'Most characters per text', 'Time per batch of lines (ms)']) {
      const field = within(panel).getByRole('textbox', { name });
      expect(field.getAttribute('aria-required')).toBe('true');
      expect(within(field.parentElement as HTMLElement).getByText('*').className).toContain(
        'text-danger',
      );
    }
    const texts = within(panel).getByRole('textbox', { name: 'Replace the texts, one per line' });
    expect(texts.hasAttribute('aria-required')).toBe(false);
    expect(panel.textContent).toContain('*required');
  });

  it('has no text outside the language files (NFR-007)', async () => {
    setLanguage('xx');
    const { container } = await renderPage(LogMaskingPanel, [[key, masking]]);
    expect(unmarked(container).filter((s) => s !== '*')).toEqual([]);
  });
});
