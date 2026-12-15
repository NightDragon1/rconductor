// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { act, fireEvent, screen } from '@testing-library/react';
import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import { renderPage, setLanguage } from '@/test/render';
import { searchDelay, UserCombobox, type Candidate } from './UserCombobox';

const hits: Candidate[] = [
  { id: 'u1', pseudonym: 'anna', has_avatar: false },
  { id: 'u2', pseudonym: 'annika', has_avatar: false },
];

function Harness({
  onPick,
  zones = [],
}: {
  onPick: (c: Candidate | null) => void;
  zones?: string[];
}) {
  const [v, setV] = useState<Candidate | null>(null);
  return (
    <>
      <label htmlFor="user">User</label>
      <UserCombobox
        control={{ id: 'user', 'aria-required': true }}
        value={v}
        zoneIDs={zones}
        onChange={(c) => {
          setV(c);
          onPick(c);
        }}
      />
    </>
  );
}

// type enters text and lets the debounce and the answer pass.
async function type(input: HTMLElement, text: string) {
  fireEvent.change(input, { target: { value: text } });
  await act(async () => {
    await vi.advanceTimersByTimeAsync(searchDelay);
  });
}

describe('user combobox (ROLE-016 Rev 3, ARIA 1.2)', () => {
  beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true }));
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it('searches from 2 characters, debounced, with the chosen zones', async () => {
    setLanguage('en');
    const get = vi.spyOn(api, 'GET').mockResolvedValue({
      data: { items: hits },
      response: new Response(null, { status: 200 }),
    } as never);
    await renderPage(() => <Harness onPick={() => undefined} zones={['z1']} />);
    const box = screen.getByRole('combobox', { name: 'User' });
    expect(box.getAttribute('aria-expanded')).toBe('false');
    await type(box, 'a');
    expect(get).not.toHaveBeenCalled();
    fireEvent.change(box, { target: { value: 'an' } });
    fireEvent.change(box, { target: { value: 'ann' } });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(searchDelay);
    });
    expect(get).toHaveBeenCalledTimes(1);
    expect(get).toHaveBeenCalledWith('/assignment-candidates', {
      params: { query: { q: 'ann', zone_id: ['z1'] } },
    });
    const list = await screen.findByRole('listbox');
    expect(box.getAttribute('aria-expanded')).toBe('true');
    expect(box.getAttribute('aria-controls')).toBe(list.id);
    // Each hit shows its picture or initial and the username.
    expect(screen.getByRole('option', { name: 'anna' })).toBeTruthy();
    expect(screen.getByRole('option', { name: 'annika' })).toBeTruthy();
  });

  it('is used with the keyboard alone', async () => {
    setLanguage('en');
    vi.spyOn(api, 'GET').mockResolvedValue({
      data: { items: hits },
      response: new Response(null, { status: 200 }),
    } as never);
    const pick = vi.fn();
    await renderPage(() => <Harness onPick={pick} />);
    const box = screen.getByRole('combobox', { name: 'User' });
    box.focus();
    await type(box, 'an');
    await screen.findAllByRole('option');
    fireEvent.keyDown(box, { key: 'ArrowDown' });
    fireEvent.keyDown(box, { key: 'ArrowDown' });
    const [first, second] = screen.getAllByRole('option') as [HTMLElement, HTMLElement];
    expect(box.getAttribute('aria-activedescendant')).toBe(second.id);
    expect(second.getAttribute('aria-selected')).toBe('true');
    fireEvent.keyDown(box, { key: 'ArrowDown' });
    expect(box.getAttribute('aria-activedescendant')).toBe(first.id);
    fireEvent.keyDown(box, { key: 'ArrowUp' });
    expect(box.getAttribute('aria-activedescendant')).toBe(second.id);
    fireEvent.keyDown(box, { key: 'Enter' });
    expect(pick).toHaveBeenLastCalledWith(hits[1]);
    expect((box as HTMLInputElement).value).toBe('annika');
    expect(box.getAttribute('aria-expanded')).toBe('false');

    // Escape closes the list and chooses nothing.
    await type(box, 'ann');
    await screen.findAllByRole('option');
    expect(pick).toHaveBeenLastCalledWith(null);
    expect(box.getAttribute('aria-expanded')).toBe('true');
    fireEvent.keyDown(box, { key: 'Escape' });
    expect(box.getAttribute('aria-expanded')).toBe('false');
    expect(box.getAttribute('aria-activedescendant')).toBeNull();
  });

  it('chooses with a click', async () => {
    setLanguage('en');
    vi.spyOn(api, 'GET').mockResolvedValue({
      data: { items: hits },
      response: new Response(null, { status: 200 }),
    } as never);
    const pick = vi.fn();
    await renderPage(() => <Harness onPick={pick} />);
    const box = screen.getByRole('combobox', { name: 'User' });
    await type(box, 'an');
    fireEvent.mouseDown(await screen.findByRole('option', { name: 'anna' }));
    expect(pick).toHaveBeenLastCalledWith(hits[0]);
  });
});
