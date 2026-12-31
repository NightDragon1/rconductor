// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { act, fireEvent, screen } from '@testing-library/react';
import { useLayoutEffect, useState } from 'react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { renderPage, setLanguage } from '@/test/render';
import { CommandInput } from './CommandInput';

// The focus goes along to the next block, also when the key comes right
// after the console was drawn again in the background (CMD-015): the key is
// pressed in the commit of a new player list, before its passive effects
// have run.

const commands = [
  {
    path: 'kick',
    description: 'Kick a player',
    params: [
      { name: 'player', type: 'player' as const },
      { name: 'reason', type: 'text' as const, optional: true },
    ],
  },
];
const steve = { name: 'Steve', value: 'Steve' };
const alex = { name: 'Alex', value: 'Alex' };

let join: () => void;
let onDrawn: (() => void) | undefined;
let sent: string[];

function Host() {
  const [value, setValue] = useState('kick Ste');
  const [players, setPlayers] = useState([steve]);
  useLayoutEffect(() => {
    join = () => setPlayers([steve, alex]);
    const press = onDrawn;
    onDrawn = undefined;
    press?.();
  }, [players]);
  return (
    <CommandInput
      value={value}
      onChange={setValue}
      walk={-1}
      onWalk={() => undefined}
      commands={commands}
      players={players}
      own={[]}
      busy={false}
      onSend={(c) => sent.push(c)}
      palette={null}
      user="me"
    />
  );
}

const field = (name: string) => screen.getByRole<HTMLInputElement>('textbox', { name });
const key = (el: HTMLElement, k: string) =>
  el.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
// joinWhile lets a player join and presses as soon as he is drawn.
const joinWhile = (press: () => void) => {
  onDrawn = press;
  act(() => join());
  expect(onDrawn).toBeUndefined(); // it was pressed
};
const joinWith = (el: HTMLElement, k: string) => joinWhile(() => key(el, k));

const open = () => renderPage(() => <Host />, []);

beforeEach(() => {
  setLanguage('en');
  sent = [];
  Element.prototype.scrollIntoView = () => undefined;
});
afterEach(() => {
  localStorage.clear();
  vi.unstubAllGlobals();
});

it('takes the focus to the next block while a player joins (CMD-015)', async () => {
  await open();
  fireEvent.click(screen.getByRole('button', { name: 'Blocks' }));
  act(() => field('player').focus());
  joinWith(field('player'), 'Tab');
  expect(screen.getByRole('button', { name: /^player\s*Steve$/ })).toBeTruthy();
  expect(document.activeElement).toBe(field('reason'));
});

it('takes the focus back to the first block after sending while a player joins (CMD-015)', async () => {
  await open();
  fireEvent.click(screen.getByRole('button', { name: 'Blocks' }));
  act(() => field('player').focus());
  fireEvent.keyDown(field('player'), { key: 'Tab' });
  joinWith(field('reason'), 'Enter');
  expect(sent).toEqual(['kick Steve']);
  expect(document.activeElement).toBe(field('Command'));
});

it('keeps focus and caret of the text while a player joins (CMD-015)', async () => {
  await open();
  const text = field('Command');
  act(() => text.focus());
  fireEvent.change(text, { target: { value: 'kick Ste now', selectionStart: 8 } });
  text.setSelectionRange(8, 8);
  fireEvent.select(text);
  joinWith(text, 'Tab');
  expect(text.value).toBe('kick Steve now');
  expect(document.activeElement).toBe(text);
  expect(text.selectionStart).toBe(11); // behind the space (take)
});

it('keeps the focus of the text for a tapped suggestion on a phone while a player joins (CMD-015)', async () => {
  vi.stubGlobal('matchMedia', () => ({
    matches: true,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  }));
  await open();
  const text = field('Command');
  act(() => text.focus());
  const line = screen.getByRole('button', { name: /Steve/ });
  joinWhile(() => {
    const free = line.dispatchEvent(
      new MouseEvent('mousedown', { bubbles: true, cancelable: true }),
    );
    expect(free).toBe(false); // the browser leaves the focus where it is
  });
  expect(text.value).toBe('kick Steve ');
  expect(document.activeElement).toBe(text);
  expect(text.selectionStart).toBe(11);
});
