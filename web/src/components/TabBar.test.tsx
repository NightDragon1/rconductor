// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { renderPage } from '@/test/render';
import { TabBar } from './TabBar';

const tabs = [
  { to: '/', label: 'Cards' },
  { to: '/topology', label: 'Topology' },
  { to: '/manage', label: 'Manage servers' },
];

const selected = () =>
  within(screen.getByRole('tablist', { name: 'Server views' }))
    .getAllByRole('tab')
    .map((e) => [e.textContent, e.getAttribute('aria-selected')]);

// The one tab bar of the pages with tabs (FB-10, D-216).
describe('TabBar', () => {
  it('is a tab list whose open tab the router tells', async () => {
    await renderPage(() => <TabBar label="Server views" tabs={tabs} />);
    expect(selected()).toEqual([
      ['Cards', 'true'],
      ['Topology', 'false'],
      ['Manage servers', 'false'],
    ]);
    const open = screen.getByRole('tab', { name: 'Cards' });
    expect(open.className).toContain('border-accent');
    expect(screen.getByRole('tab', { name: 'Topology' }).className).toContain('text-muted');
    expect(open.getAttribute('href')).toBe('/');
  });

  it('takes the open tab from the page when it names one', async () => {
    await renderPage(() => <TabBar label="Server views" tabs={tabs} current="/manage" />);
    expect(selected()).toEqual([
      ['Cards', 'false'],
      ['Topology', 'false'],
      ['Manage servers', 'true'],
    ]);
  });

  it('never scrolls up and down and hides the sideways scrollbar', async () => {
    await renderPage(() => <TabBar label="Server views" tabs={tabs} />);
    const bar = screen.getByRole('tablist');
    for (const c of ['overflow-x-auto', 'overflow-y-hidden', '[scrollbar-width:none]']) {
      expect(bar.className).toContain(c);
    }
    // The phone check of the layout lets it scroll sideways on purpose.
    expect(bar.hasAttribute('data-scrolls')).toBe(true);
  });
});
