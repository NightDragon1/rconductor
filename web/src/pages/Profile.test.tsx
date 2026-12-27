// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import { meKey } from '@/api/me';
import { formatDateTime } from '@/lib/datetime';
import i18n, { languages } from '@/i18n';
import { renderPage, setLanguage } from '@/test/render';
import { ProfilePage } from './Profile';

const base = {
  id: 'u1',
  pseudonym: 'kiwi',
  role: 'member',
  contacts: {},
  has_avatar: false,
  disabled: false,
  is_emergency: false,
  supporters_allowed: false,
  created_at: '2027-01-01T10:00:00Z',
  totp_enabled: false,
  email_set: true,
  email: 'old@example.org',
  pseudonym_change_interval: 14 * 86400,
};
const sf = { enabled: false, required: false, email: 'old@example.org' };
const data = (me: object): [readonly unknown[], unknown][] => [
  [meKey, { ...base, ...me }],
  [['me', 'second-factor'], sf],
];
const reply = (status: number, error?: object) =>
  ({
    data: status < 300 ? base : undefined,
    error,
    response: new Response(null, { status }),
  }) as never;

function card() {
  return screen.getByRole('region', { name: 'Account details' });
}
const field = (name: string) => within(card()).getByRole('textbox', { name });

describe('account details card (FB-12, FB-14; D-212, D-213)', () => {
  afterEach(() => vi.restoreAllMocks());

  it('shows the fields in order, marks the required ones and explains the *', async () => {
    setLanguage('en');
    await renderPage(ProfilePage, data({ first_name: 'Kim', last_name: 'Lee' }));
    const c = card();
    expect(
      within(c).getByText(
        'Others see your username and picture. Name, email and contacts only those who manage you.',
      ),
    ).toBeTruthy();
    expect(within(c).getByRole('button', { name: 'Change picture' })).toBeTruthy();
    const labels = [...c.querySelectorAll('label')].map((l) => l.textContent);
    expect(labels).toEqual(['Username*', 'First name', 'Last name', 'Email address*', 'Language']);
    for (const name of ['Username', 'Email address'])
      expect(field(name).getAttribute('aria-required')).toBe('true');
    for (const name of ['First name', 'Last name'])
      expect(field(name).hasAttribute('aria-required')).toBe(false);
    expect((field('First name') as HTMLInputElement).value).toBe('Kim');
    expect((field('Last name') as HTMLInputElement).value).toBe('Lee');
    // Without a lock there is no hint (FB-12, owner 15.12.2026).
    expect(within(c).queryByText(/once every/)).toBeNull();
    expect(within(c).getByText('For notifications and to recover your account.')).toBeTruthy();
    expect(within(c).getByRole('heading', { name: 'Contacts' })).toBeTruthy();
    expect(within(c).getByRole('button', { name: 'Add contact' })).toBeTruthy();
    expect(within(c).getByText('required').textContent).toBe('*required');
    // Nothing changed: the bar has no count, its buttons are off.
    expect(within(c).queryByText(/unsaved change/)).toBeNull();
    expect(
      (within(c).getByRole('button', { name: 'Save changes' }) as HTMLButtonElement).disabled,
    ).toBe(true);
  });

  it('offers the languages under their own name and saves the choice (NFR-007)', async () => {
    setLanguage('en');
    i18n.addResourceBundle('de', 'translation', {});
    languages.push({ code: 'de', name: 'Deutsch' });
    const patch = vi.spyOn(api, 'PATCH').mockResolvedValue(reply(200));
    await renderPage(ProfilePage, data({ language: 'en' }));
    const select = within(card()).getByRole('combobox', { name: 'Language' });
    expect(
      within(select)
        .getAllByRole('option')
        .map((o) => o.textContent),
    ).toEqual(['English', 'Deutsch']);
    fireEvent.change(select, { target: { value: 'de' } });
    fireEvent.click(within(card()).getByRole('button', { name: 'Save changes' }));
    await waitFor(() => expect(patch).toHaveBeenCalledWith('/me', { body: { language: 'de' } }));
    languages.pop();
  });

  it('saves first and last name apart, without a password when the address stays', async () => {
    setLanguage('en');
    const patch = vi.spyOn(api, 'PATCH').mockResolvedValue(reply(200));
    await renderPage(ProfilePage, data({}));
    fireEvent.change(field('First name'), { target: { value: ' Kim ' } });
    fireEvent.change(field('Last name'), { target: { value: 'Lee' } });
    fireEvent.change(field('Username'), { target: { value: 'kiwi2' } });
    expect(within(card()).getByText('3 unsaved changes')).toBeTruthy();
    // Editing shows no hint either (FB-12, owner 15.12.2026).
    expect(within(card()).queryByText(/once every/)).toBeNull();
    fireEvent.click(within(card()).getByRole('button', { name: 'Save changes' }));
    await waitFor(() => expect(patch).toHaveBeenCalled());
    expect(patch.mock.calls[0]?.[1]).toEqual({
      body: { pseudonym: 'kiwi2', first_name: 'Kim', last_name: 'Lee' },
    });
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(await screen.findByText('Changes saved.')).toBeTruthy();
  });

  it('asks for the password for a new address and names a wrong one', async () => {
    setLanguage('en');
    const patch = vi
      .spyOn(api, 'PATCH')
      .mockResolvedValueOnce(reply(422, { reason: 'password_wrong' }))
      .mockResolvedValueOnce(reply(422, { reason: 'code_used' }));
    await renderPage(ProfilePage, data({ totp_enabled: true }));
    fireEvent.change(field('Email address'), { target: { value: 'new@example.org' } });
    fireEvent.change(field('Last name'), { target: { value: 'Lee' } });
    fireEvent.click(within(card()).getByRole('button', { name: 'Save changes' }));
    const dialog = await screen.findByRole('dialog', { name: 'Confirm with your password' });
    expect(patch).not.toHaveBeenCalled();
    expect(within(dialog).getByText('New email address')).toBeTruthy();
    expect(
      within(dialog).getByText('Your other changes are saved together with these.'),
    ).toBeTruthy();
    fireEvent.change(within(dialog).getByLabelText('Password*'), { target: { value: 'pw' } });
    fireEvent.change(within(dialog).getByLabelText('Code from your authenticator app*'), {
      target: { value: '123456' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Apply changes' }));
    expect((await within(dialog).findByRole('alert')).textContent).toBe('Password wrong.');
    expect(patch.mock.calls[0]?.[1]).toEqual({
      body: { last_name: 'Lee', email: 'new@example.org', password: 'pw', code: '123456' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Apply changes' }));
    await waitFor(() =>
      expect(within(dialog).getByRole('alert').textContent).toBe(
        'This code was used already. Wait for the next one.',
      ),
    );
  });

  it('refuses an empty required field before it asks the server', async () => {
    setLanguage('en');
    const patch = vi.spyOn(api, 'PATCH').mockResolvedValue(reply(200));
    await renderPage(ProfilePage, data({}));
    fireEvent.change(field('Email address'), { target: { value: '  ' } });
    fireEvent.change(field('Username'), { target: { value: '' } });
    fireEvent.click(within(card()).getByRole('button', { name: 'Save changes' }));
    for (const name of ['Email address', 'Username']) {
      const input = field(name);
      expect(input.getAttribute('aria-invalid')).toBe('true');
      const said = (input.getAttribute('aria-describedby') ?? '')
        .split(' ')
        .map((id) => document.getElementById(id)?.textContent);
      expect(said).toContain('Enter a value.');
    }
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(patch).not.toHaveBeenCalled();
  });

  it('shows a pending address with resend and cancel', async () => {
    setLanguage('en');
    const post = vi.spyOn(api, 'POST').mockResolvedValue(reply(202));
    const del = vi.spyOn(api, 'DELETE').mockResolvedValue(reply(204));
    await renderPage(
      ProfilePage,
      data({ pending_email: 'new@example.org', pending_expires_at: '2027-01-05T10:00:00Z' }),
    );
    const box = within(card()).getByRole('region', { name: 'Pending confirmation' });
    expect(
      within(box).getByText(
        `We sent a link to new@example.org. Until you confirm it, old@example.org stays in use. The link is valid until ${formatDateTime('2027-01-05T10:00:00Z', 'en')}.`,
      ),
    ).toBeTruthy();
    fireEvent.click(within(box).getByRole('button', { name: 'Resend link' }));
    await waitFor(() => expect(post).toHaveBeenCalledWith('/me/email/resend'));
    fireEvent.click(within(box).getByRole('button', { name: 'Cancel change' }));
    await waitFor(() => expect(del).toHaveBeenCalledWith('/me/email/pending'));
  });

  it('locks the username within the interval and names the next change', async () => {
    setLanguage('en');
    await renderPage(
      ProfilePage,
      data({
        pseudonym_changed_at: '2027-01-01T10:00:00Z',
        pseudonym_change_after: '2027-01-15T10:00:00Z',
      }),
    );
    expect((field('Username') as HTMLInputElement).disabled).toBe(true);
    expect(
      within(card()).getByText(
        `You can change it once every 14 days. Next change: ${formatDateTime('2027-01-15T10:00:00Z', 'en')}`,
      ),
    ).toBeTruthy();
  });

  it('shows the username hint only during the lock (FB-12, owner 15.12.2026)', async () => {
    setLanguage('en');
    await renderPage(ProfilePage, data({ pseudonym_changed_at: '2026-11-01T10:00:00Z' }));
    expect((field('Username') as HTMLInputElement).disabled).toBe(false);
    expect(within(card()).queryByText(/once every|Next change/)).toBeNull();
    fireEvent.change(field('Username'), { target: { value: 'kiwi3' } });
    expect(within(card()).queryByText(/once every|Next change/)).toBeNull();
  });

  it('discards all changes', async () => {
    setLanguage('en');
    await renderPage(ProfilePage, data({ first_name: 'Kim' }));
    fireEvent.change(field('First name'), { target: { value: 'Kai' } });
    fireEvent.click(within(card()).getByRole('button', { name: 'Add contact' }));
    fireEvent.change(within(card()).getByLabelText('Kind of contact'), {
      target: { value: 'discord' },
    });
    fireEvent.change(within(card()).getByRole('textbox', { name: 'Contact' }), {
      target: { value: 'kai#1' },
    });
    expect(within(card()).getByText('2 unsaved changes')).toBeTruthy();
    fireEvent.click(within(card()).getByRole('button', { name: 'Discard' }));
    expect(within(card()).queryByText(/unsaved change/)).toBeNull();
    expect((field('First name') as HTMLInputElement).value).toBe('Kim');
    expect(within(card()).queryByRole('textbox', { name: 'Contact' })).toBeNull();
  });

  // FB-8: a mail that fails is told as such, never as a wrong password.
  it('tells a failed mail, not a wrong password', async () => {
    setLanguage('en');
    vi.spyOn(api, 'PATCH').mockResolvedValue(reply(503, { reason: 'busy' }));
    await renderPage(ProfilePage, data({}));
    fireEvent.change(field('Email address'), { target: { value: 'new@example.org' } });
    fireEvent.click(within(card()).getByRole('button', { name: 'Save changes' }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.change(within(dialog).getByLabelText('Password*'), { target: { value: 'pw' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Apply changes' }));
    expect((await screen.findByRole('alert')).textContent).toBe(
      'Your other changes are saved. The mail to new@example.org could not be sent, so the address did not change. Try again later.',
    );
    expect(screen.queryByText('Password wrong.')).toBeNull();
  });

  // FB-16, D-260: a mail setup that cannot work is told as such; only a
  // time-out or a refusal of the server is worth another try. The
  // category itself is never shown.
  const failed = (category: string) =>
    reply(503, { reason: 'busy', detail: `the confirmation mail could not be sent: ${category}` });
  const setup =
    'Email delivery is not set up correctly. An administrator has to check the mail settings.';
  const changeEmail = async () => {
    fireEvent.change(field('Email address'), { target: { value: 'new@example.org' } });
    fireEvent.click(within(card()).getByRole('button', { name: 'Save changes' }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.change(within(dialog).getByLabelText('Password*'), { target: { value: 'pw' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Apply changes' }));
    return (await screen.findByRole('alert')).textContent;
  };
  it.each(['auth', 'tls', 'untrusted', 'pin_missing', 'pin_mismatch', 'no_starttls', 'connect'])(
    'tells a mail setup that is not right, not to try again (%s)',
    async (category) => {
      setLanguage('en');
      vi.spyOn(api, 'PATCH').mockResolvedValue(failed(category));
      await renderPage(ProfilePage, data({}));
      const text = await changeEmail();
      expect(text).toBe(
        `Your other changes are saved. The mail to new@example.org could not be sent, so the address did not change. ${setup}`,
      );
      expect(text).not.toContain(category);
    },
  );
  it.each(['timeout', 'rejected'])('asks to try again later (%s)', async (category) => {
    setLanguage('en');
    vi.spyOn(api, 'PATCH').mockResolvedValue(failed(category));
    await renderPage(ProfilePage, data({}));
    expect(await changeEmail()).toContain('Try again later.');
  });
  it.each([
    ['pin_mismatch', setup],
    ['untrusted', setup],
    ['timeout', 'The mail could not be sent. Try again later.'],
    ['rejected', 'The mail could not be sent. Try again later.'],
  ])('tells why a resent link failed (%s)', async (category, text) => {
    setLanguage('en');
    vi.spyOn(api, 'POST').mockResolvedValue(failed(category));
    await renderPage(
      ProfilePage,
      data({ pending_email: 'new@example.org', pending_expires_at: '2027-01-05T10:00:00Z' }),
    );
    const box = within(card()).getByRole('region', { name: 'Pending confirmation' });
    fireEvent.click(within(box).getByRole('button', { name: 'Resend link' }));
    await waitFor(() => expect(box.textContent).toContain(text));
  });
});

describe('password card (FB-12, FB-14)', () => {
  afterEach(() => vi.restoreAllMocks());

  it('marks its fields required and changes the password', async () => {
    setLanguage('en');
    const post = vi.spyOn(api, 'POST').mockResolvedValue(reply(204));
    await renderPage(ProfilePage, data({}));
    const c = screen.getByRole('region', { name: 'Password' });
    const labels = [...c.querySelectorAll('label')].map((l) => l.textContent);
    expect(labels).toEqual(['Current password*', 'New password*', 'Repeat the new password*']);
    for (const l of c.querySelectorAll('label'))
      expect(document.getElementById(l.htmlFor)?.getAttribute('aria-required')).toBe('true');
    expect(within(c).getByText('required')).toBeTruthy();
    const input = (name: string) => within(c).getByLabelText(`${name}*`);
    fireEvent.change(input('Current password'), { target: { value: 'old-password-1' } });
    fireEvent.change(input('New password'), { target: { value: 'new-password-12' } });
    fireEvent.change(input('Repeat the new password'), { target: { value: 'new-password-12' } });
    fireEvent.click(within(c).getByRole('button', { name: 'Change password' }));
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith('/me/password', {
        body: { current_password: 'old-password-1', new_password: 'new-password-12' },
      }),
    );
    expect(await within(c).findByText('Password changed.')).toBeTruthy();
  });
});
