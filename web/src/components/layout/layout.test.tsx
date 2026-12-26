// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { setLanguage, unmarked } from '@/test/render';
import { ActionBar } from './ActionBar';
import { DataTable } from './DataTable';
import { Field } from './Field';
import { RequiredLegend } from './RequiredLegend';
import { Section } from './Section';

// The building blocks of every page (FB-14).
beforeEach(() => setLanguage('en'));
afterEach(() => setLanguage('en'));

describe('Section', () => {
  it('is a card named by its heading, with description and actions', () => {
    render(
      <Section title="Account details" description="Your name." actions={<button>Edit</button>}>
        <p>body</p>
      </Section>,
    );
    const region = screen.getByRole('region', { name: 'Account details' });
    expect(region.className).toContain('p-card');
    expect(screen.getByRole('heading', { level: 2, name: 'Account details' })).toBeTruthy();
    expect(screen.getByText('Your name.').className).toContain('text-muted');
    expect(screen.getByRole('button', { name: 'Edit' })).toBeTruthy();
    expect(screen.getByText('body')).toBeTruthy();
  });

  it('takes a lower heading below a heading of its own', () => {
    render(
      <Section title="Sessions" level={3}>
        <p>body</p>
      </Section>,
    );
    expect(screen.getByRole('heading', { level: 3, name: 'Sessions' })).toBeTruthy();
    expect(screen.getByRole('region', { name: 'Sessions' })).toBeTruthy();
  });

  it('stands without a heading', () => {
    const { container } = render(
      <Section>
        <p>only</p>
      </Section>,
    );
    expect(container.querySelector('h2')).toBeNull();
    expect(container.querySelector('section')?.hasAttribute('aria-labelledby')).toBe(false);
  });
});

describe('Field', () => {
  it('ties label, hint and error to the control', () => {
    render(
      <Field label="Email" hint="Where links go." error="Not an address" width="long">
        {(c) => <input {...c} />}
      </Field>,
    );
    const input = screen.getByLabelText('Email');
    expect(input.getAttribute('aria-invalid')).toBe('true');
    const described = (input.getAttribute('aria-describedby') ?? '').split(' ');
    expect(described.map((id) => document.getElementById(id)?.textContent)).toEqual([
      'Where links go.',
      'Not an address',
    ]);
    expect(screen.getByText('Not an address').className).toContain('text-danger');
    expect(input.parentElement?.className).toContain('max-w-field-long');
  });

  it('marks a required field with a red * and aria-required', () => {
    render(
      <Field label="First name" required width="short">
        {(c) => <input {...c} />}
      </Field>,
    );
    // The * is hidden from screen readers: the name stays the label.
    const input = screen.getByRole('textbox', { name: 'First name' });
    expect(input.getAttribute('aria-required')).toBe('true');
    const star = screen.getByText('*');
    expect(star.className).toContain('text-danger');
    expect(star.getAttribute('aria-hidden')).toBe('true');
    expect(input.parentElement?.className).toContain('max-w-field-short');
  });

  it('leaves an optional field without marks', () => {
    render(<Field label="Phone">{(c) => <input {...c} />}</Field>);
    const input = screen.getByLabelText('Phone');
    expect(input.hasAttribute('aria-required')).toBe(false);
    expect(input.hasAttribute('aria-invalid')).toBe(false);
    expect(input.hasAttribute('aria-describedby')).toBe(false);
    expect(screen.queryByText('*')).toBeNull();
  });

  it('gives every field its own id', () => {
    render(
      <>
        <Field label="A">{(c) => <input {...c} />}</Field>
        <Field label="B">{(c) => <input {...c} />}</Field>
      </>,
    );
    expect(screen.getByLabelText('A').id).not.toBe(screen.getByLabelText('B').id);
  });
});

describe('RequiredLegend', () => {
  it('explains the red *', () => {
    const { container } = render(<RequiredLegend />);
    expect(container.textContent).toBe('*required');
    expect(screen.getByText('*').className).toContain('text-danger');
  });
});

describe('ActionBar', () => {
  it('counts unsaved changes and offers Discard and Save changes', () => {
    const discard = vi.fn();
    const save = vi.fn();
    render(<ActionBar changes={2} onDiscard={discard} onSave={save} />);
    expect(screen.getByRole('status').textContent).toBe('2 unsaved changes');
    fireEvent.click(screen.getByRole('button', { name: 'Discard' }));
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }));
    expect(discard).toHaveBeenCalledOnce();
    expect(save).toHaveBeenCalledOnce();
  });

  it('says one change in the singular', () => {
    render(<ActionBar changes={1} />);
    expect(screen.getByRole('status').textContent).toBe('1 unsaved change');
  });

  it('turns both buttons off without changes and while busy', () => {
    const { rerender } = render(<ActionBar changes={0} />);
    expect(screen.getByRole('status').textContent).toBe('');
    for (const name of ['Discard', 'Save changes'])
      expect((screen.getByRole('button', { name }) as HTMLButtonElement).disabled).toBe(true);
    rerender(<ActionBar changes={3} busy />);
    for (const name of ['Discard', 'Save changes'])
      expect((screen.getByRole('button', { name }) as HTMLButtonElement).disabled).toBe(true);
  });

  it('is a plain row of actions without changes', () => {
    render(
      <ActionBar>
        <button>Delete</button>
      </ActionBar>,
    );
    expect(screen.queryByRole('status')).toBeNull();
    expect(screen.getAllByRole('button').map((b) => b.textContent)).toEqual(['Delete']);
  });
});

describe('DataTable', () => {
  const rows = [
    { id: 'a', name: 'alpha' },
    { id: 'b', name: 'beta' },
  ];
  const columns = [{ key: 'name', header: 'Name', cell: (r: (typeof rows)[number]) => r.name }];

  it('shows a header and a row per entry', () => {
    render(<DataTable label="Users" columns={columns} rows={rows} rowKey={(r) => r.id} />);
    const table = screen.getByRole('table', { name: 'Users' });
    expect(table.querySelector('th')?.getAttribute('scope')).toBe('col');
    expect(screen.getAllByRole('row').map((r) => r.textContent)).toEqual(['Name', 'alpha', 'beta']);
  });

  it('shows the empty text instead of an empty table', () => {
    render(
      <DataTable label="Users" columns={columns} rows={[]} rowKey={(r) => r.id} empty="None" />,
    );
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.getByText('None')).toBeTruthy();
  });

  it('marks rows and shows a detail line below a row', () => {
    render(
      <DataTable
        label="Users"
        columns={[...columns, { key: 'x', header: '', cell: () => 'x' }]}
        rows={rows}
        rowKey={(r) => r.id}
        rowProps={(r) => ({ 'aria-selected': r.id === 'b', className: 'mark' })}
        detail={(r) => r.id === 'a' && 'more of alpha'}
      />,
    );
    const all = screen.getAllByRole('row');
    expect(all.map((r) => r.textContent)).toEqual(['Name', 'alphax', 'more of alpha', 'betax']);
    expect(all[3]?.getAttribute('aria-selected')).toBe('true');
    expect(all[3]?.className).toContain('mark');
    expect(all[3]?.className).toContain('border-t');
    expect(all[2]?.querySelector('td')?.getAttribute('colspan')).toBe('2');
  });
});

// NFR-007: the texts of the blocks come from the language file.
describe('texts of the building blocks', () => {
  it('has no text outside the language files', () => {
    setLanguage('xx');
    const { container } = render(
      <>
        <RequiredLegend />
        <ActionBar changes={2} />
      </>,
    );
    expect(unmarked(container).filter((s) => s !== '*')).toEqual([]);
  });
});
