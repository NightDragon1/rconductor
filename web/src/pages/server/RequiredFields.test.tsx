// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { fireEvent, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { serversKey } from '@/api/servers';
import { templatesKey } from '@/api/templates';
import { zonesKey } from '@/api/zones';
import type { Command } from '@/lib/commandform';
import { renderPage, setLanguage } from '@/test/render';
import { CommandCard, TemplateCard } from './CommandsTab';
import { MultiCommand } from './MultiCommand';
import { TemplatesPanel } from './TemplatesPanel';

// The required fields of the forms on the server page (FB-14): a red * at
// the label, aria-required on the control and the legend "* required" once
// per form; an optional field has neither.
function expectRequired(form: HTMLElement, name: string) {
  const label = within(form).getByText(
    (_, el) => el?.tagName === 'LABEL' && el.textContent === `${name}*`,
  );
  const star = within(label).getByText('*');
  expect(star.className).toContain('text-danger');
  expect(star.getAttribute('aria-hidden')).toBe('true');
  const control = within(form).getByRole('textbox', { name });
  expect(control.getAttribute('aria-required')).toBe('true');
}

function expectLegend(form: HTMLElement) {
  const legends = [...form.querySelectorAll('p')].filter((p) => p.textContent === '*required');
  expect(legends).toHaveLength(1);
  expect(within(legends[0] as HTMLElement).getByText('*').className).toContain('text-danger');
}

const noop = () => undefined;
const kick: Command = {
  path: 'kick',
  description: 'Kick a player',
  params: [
    { name: 'player', type: 'player' },
    { name: 'mode', type: 'choice', values: ['soft', 'hard'] },
    { name: 'reason', type: 'text', optional: true },
  ],
};

describe('required fields on the server page', () => {
  it('marks the required parameters of a command card', async () => {
    setLanguage('en');
    await renderPage(() => (
      <CommandCard
        c={kick}
        values={{}}
        players={[]}
        listId="p"
        busy={false}
        isPlayer={() => true}
        onChange={noop}
        onFocusPlayer={noop}
        onRun={noop}
      />
    ));
    const form = screen.getByRole('form', { name: 'kick' });
    expectRequired(form, 'player');
    const mode = within(form).getByRole('radiogroup', { name: 'mode' });
    expect(mode.getAttribute('aria-required')).toBe('true');
    const reason = within(form).getByRole('textbox', { name: 'reason (optional)' });
    expect(reason.hasAttribute('aria-required')).toBe(false);
    expectLegend(form);
    // An empty required field says nothing yet; the * stands for it.
    expect(within(form).queryByText('This field is required.')).toBeNull();
  });

  it('gives a command without required parameters no legend', async () => {
    setLanguage('en');
    await renderPage(() => (
      <CommandCard
        c={{ path: 'weather', description: '', params: [] }}
        values={{}}
        players={[]}
        listId="p"
        busy={false}
        isPlayer={() => true}
        onChange={noop}
        onFocusPlayer={noop}
        onRun={noop}
      />
    ));
    expect(screen.queryByText(/required/)).toBeNull();
    expect(screen.queryByText('*')).toBeNull();
  });

  it('marks the placeholders of a template card', async () => {
    setLanguage('en');
    const tmpl = {
      id: '00000000-0000-4000-8000-000000000001',
      name: 'kick one',
      template: 'kick {player}',
      placeholders: ['player'],
    } as never;
    await renderPage(() => (
      <TemplateCard
        tmpl={tmpl}
        values={{}}
        players={[]}
        listId="p"
        busy={false}
        isPlayer={() => true}
        action="Run"
        onChange={noop}
        onFocusPlayer={noop}
        onRun={noop}
      />
    ));
    const form = screen.getByRole('form', { name: 'kick one' });
    expectRequired(form, 'player');
    expectLegend(form);
  });

  it('marks name and command of a new template', async () => {
    setLanguage('en');
    await renderPage(
      () => <TemplatesPanel serverId="s1" isPlayer={() => true} open onClose={noop} onUse={noop} />,
      [
        [templatesKey('s1'), []],
        [['players', 's1'], { available: true, players: [] }],
      ],
    );
    fireEvent.click(screen.getByRole('button', { name: 'New template' }));
    const form = screen.getByRole('form', { name: 'New template' });
    expectRequired(form, 'Name');
    expectRequired(form, 'Command');
    expectLegend(form);
  });

  it('marks the servers and the command of the multi command', async () => {
    setLanguage('en');
    await renderPage(
      () => <MultiCommand current="s1" open onClose={noop} />,
      [
        [serversKey, [{ id: 's1', name: 'alpha', number: 1, groups: [], status: 'connected' }]],
        [zonesKey, []],
      ],
    );
    const dialog = screen.getByRole('dialog');
    const form = dialog.querySelector('form') as HTMLElement;
    expectRequired(form, 'Command');
    const servers = within(form).getByRole('group', { name: 'Servers' });
    expect(within(servers).getByText('*').className).toContain('text-danger');
    expectLegend(form);
  });
});
