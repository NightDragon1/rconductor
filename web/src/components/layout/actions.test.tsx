// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { buttonVariants } from '@/components/ui/button';
import { setLanguage } from '@/test/render';
import { actionsColumn, DataTable } from './DataTable';
import { LinkList } from './LinkList';
import { RowMenu } from './RowMenu';

// Buttons and links (FB-24, D-299–D-302): four kinds of buttons, the
// menu "···" of a table row, a list of targets whose whole row is the link.
beforeEach(() => setLanguage('en'));

describe('Button kinds', () => {
  it('knows primary, secondary, quiet and danger', () => {
    for (const v of ['primary', 'secondary', 'quiet', 'danger'] as const) {
      expect(buttonVariants({ variant: v })).toBeTruthy();
    }
    expect(buttonVariants({ variant: 'primary' })).toContain('bg-accent');
    expect(buttonVariants({ variant: 'danger' })).toContain('bg-danger');
    expect(buttonVariants()).toBe(buttonVariants({ variant: 'primary' }));
  });
});

// key sends a key to the focused element, as the keyboard does.
const key = (k: string) => fireEvent.keyDown(document.activeElement ?? document.body, { key: k });

describe('RowMenu', () => {
  it('is a button "More actions" with a menu after ARIA, run by the keyboard', async () => {
    const name = vi.fn();
    const revoke = vi.fn();
    render(
      <RowMenu
        items={[
          { label: 'Set display name', onSelect: name },
          { label: 'Revoke', onSelect: revoke, danger: true },
        ]}
      />,
    );
    const trigger = screen.getByRole('button', { name: 'More actions' });
    expect(trigger.textContent).toBe('···');
    expect(trigger.getAttribute('aria-haspopup')).toBe('menu');
    trigger.focus();
    key('Enter');
    await screen.findByRole('menu');
    const items = screen.getAllByRole('menuitem');
    expect(items.map((i) => i.textContent)).toEqual(['Set display name', 'Revoke']);
    expect(items[1]?.className).toContain('text-danger');
    await waitFor(() => expect(document.activeElement).toBe(items[0]));
    key('ArrowDown');
    await waitFor(() => expect(document.activeElement).toBe(items[1]));
    key('Enter');
    expect(revoke).toHaveBeenCalledTimes(1);
    expect(name).not.toHaveBeenCalled();
    await waitFor(() => expect(screen.queryByRole('menu')).toBeNull());
  });

  it('closes with Escape and runs nothing', async () => {
    const name = vi.fn();
    render(<RowMenu items={[{ label: 'Set display name', onSelect: name }]} />);
    screen.getByRole('button', { name: 'More actions' }).focus();
    key('Enter');
    await screen.findByRole('menu');
    key('Escape');
    await waitFor(() => expect(screen.queryByRole('menu')).toBeNull());
    expect(name).not.toHaveBeenCalled();
  });
});

describe('DataTable actions column', () => {
  it('has a fixed width and does not wrap', () => {
    render(
      <DataTable
        label="Agents"
        rows={[{ id: 'a' }]}
        rowKey={(r) => r.id}
        columns={[
          { key: 'name', header: 'Name', cell: (r) => r.id },
          actionsColumn('Actions', () => <button type="button">Approve</button>),
        ]}
      />,
    );
    const header = screen.getByRole('columnheader', { name: 'Actions' });
    const cell = screen.getByRole('button', { name: 'Approve' }).closest('td') as HTMLElement;
    for (const el of [header, cell]) {
      expect(el.className).toContain('w-44');
      expect(el.className).toContain('whitespace-nowrap');
      expect(el.className).toContain('text-right');
    }
  });
});

async function inRouter(ui: React.ReactNode) {
  const router = createRouter({
    routeTree: createRootRoute({ component: () => ui }),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  });
  render(<RouterProvider router={router} />);
  await waitFor(() => expect(router.state.status).toBe('idle'));
}

describe('LinkList', () => {
  it('makes the whole row the link, with a chevron, focus and hover', async () => {
    await inRouter(
      <LinkList
        label="Needs attention"
        items={[
          { key: 's1', to: '/consoles', children: <span>alpha is offline</span> },
          { key: 's2', to: '/servers', children: <span>bob account locked</span> },
        ]}
      />,
    );
    const list = await screen.findByRole('list', { name: 'Needs attention' });
    const links = screen.getAllByRole('link');
    expect(links).toHaveLength(2);
    const first = links[0] as HTMLElement;
    expect(list.contains(first)).toBe(true);
    expect(first.textContent).toContain('alpha is offline');
    expect(first.getAttribute('href')).toBe('/consoles');
    expect(first.className).toContain('hover:bg-surface-raised');
    expect(first.className).toContain('focus-visible:outline');
    expect(first.querySelector('svg[data-chevron]')).toBeTruthy();
    expect(first.className).not.toContain('underline');
    first.focus();
    expect(document.activeElement).toBe(first);
  });
});
