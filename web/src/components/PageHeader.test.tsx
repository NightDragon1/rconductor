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

  // On a phone it wraps instead (FB-26), only from md on is it one line.
  it('keeps the description to one line of fixed height with its full text in the title', () => {
    const long = 'A description far longer than any phone is wide. '.repeat(5);
    render(<PageHeader title="Servers" description={long} />);
    const line = screen.getByText(long.trim());
    expect(line.className).toContain('md:h-head-line');
    expect(line.className).toContain('md:truncate');
    expect(line.getAttribute('title')).toBe(long);
  });

  it('takes the full text of a description or title that is not a string', () => {
    render(
      <PageHeader
        title={<b>survival</b>}
        titleText="#1 survival"
        description={<a href="/servers">Servers</a>}
        descriptionText="Servers / survival"
      />,
    );
    expect(screen.getByRole('heading', { level: 1 }).getAttribute('title')).toBe('#1 survival');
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
