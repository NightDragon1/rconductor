// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { PageHeader } from './PageHeader';

// Every page heading carries one grey line of description (O4); the head
// has a fixed height up to the tab bar (FB-13).
describe('PageHeader', () => {
  it('shows the heading, its description in grey and further lines', () => {
    render(
      <PageHeader title="Agents" description="One agent per host." actions={<button>Pair</button>}>
        <p>2 paired</p>
      </PageHeader>,
    );
    expect(screen.getByRole('heading', { level: 1, name: 'Agents' })).toBeTruthy();
    expect(screen.getByText('One agent per host.').className).toContain('text-muted');
    expect(screen.getByText('2 paired')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Pair' })).toBeTruthy();
  });

  // D-329: the texts of the interface are never cut; they are short enough
  // for one line on a desktop and wrap where they are not.
  it('never cuts a description or title of the interface', () => {
    const long = 'A description far longer than any phone is wide. '.repeat(5);
    render(<PageHeader title="Servers" description={long} />);
    const line = screen.getByText(long.trim());
    for (const el of [line, screen.getByRole('heading', { level: 1 })]) {
      expect(el.className).not.toMatch(/truncate|ellipsis/);
      expect(el.getAttribute('title')).toBeNull();
    }
    expect(line.className).toContain('min-h-head-line');
  });

  // Names people gave may be long: they are cut, with the full text at hand.
  it('cuts a description or title with names and keeps the full text', () => {
    render(
      <PageHeader
        title={<b>survival</b>}
        titleText="#1 survival"
        description={<a href="/servers">Servers</a>}
        descriptionText="Servers / survival"
      />,
    );
    expect(screen.getByRole('heading', { level: 1 }).getAttribute('title')).toBe('#1 survival');
    expect(screen.getByRole('heading', { level: 1 }).className).toContain('truncate');
    expect(screen.getByRole('link').parentElement?.getAttribute('title')).toBe(
      'Servers / survival',
    );
  });

  it('puts the tab bar right below the description, further lines below the tabs', () => {
    const { container } = render(
      <PageHeader title="Servers" description="All servers." tabs={<div role="tablist" />}>
        <p>3 servers</p>
      </PageHeader>,
    );
    const slot = container.querySelector('[data-page-tabs]');
    expect(slot?.previousElementSibling?.hasAttribute('data-page-description')).toBe(true);
    expect(slot?.querySelector('[role=tablist]')).toBeTruthy();
    expect(slot?.nextElementSibling?.textContent).toBe('3 servers');
  });

  it('keeps the place of the tab bar without tabs, with no height of its own', () => {
    const { container } = render(<PageHeader title="Audit" description="Who did what." />);
    const slot = container.querySelector('[data-page-tabs]');
    expect(slot).toBeTruthy();
    expect(slot?.childElementCount).toBe(0);
    expect(slot?.className).toBe('not-empty:pt-head-tabs');
  });

  it('has a title row of fixed height with the actions in it', () => {
    render(<PageHeader title="Users" description="d" actions={<button>Invite</button>} />);
    const row = screen.getByRole('heading', { level: 1 }).parentElement;
    expect(row?.className).toContain('h-head-title');
    expect(row?.textContent).toContain('Invite');
  });
});
