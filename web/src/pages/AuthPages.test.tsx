// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { fireEvent, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import { ownAssignmentsKey } from '@/api/zones';
import { PasswordConfirmDialog } from '@/components/PasswordConfirmDialog';
import { renderPage, setLanguage } from '@/test/render';
import { ChangePasswordPage } from './ChangePassword';
import { InvitePage } from './Invite';
import { LoginPage } from './Login';
import { ProfileAssignmentsPage } from './ProfileAssignments';
import { RecoverPage } from './Recover';

// labelsOf names the labels of a form with their marks, and checks that a
// marked field is required for screen readers, too.
function labelsOf(form: HTMLElement) {
  return [...form.querySelectorAll('label')].map((l) => {
    const control = document.getElementById(l.htmlFor);
    const marked = l.textContent?.endsWith('*') ?? false;
    expect(control?.getAttribute('aria-required') === 'true').toBe(marked);
    return l.textContent;
  });
}

function formOf(button: string) {
  return screen.getByRole('button', { name: button }).closest('form') as HTMLElement;
}

// FB-14: the pages outside the shell use the building blocks: required
// fields with a red * and aria-required, "* required" once per form, one
// title size.
describe('sign-in pages on the building blocks (FB-14)', () => {
  beforeEach(() => setLanguage('en'));
  afterEach(() => {
    vi.restoreAllMocks();
    window.location.hash = '';
  });

  it('sign-in', async () => {
    await renderPage(LoginPage);
    const form = formOf('Sign in');
    expect(labelsOf(form)).toEqual(['Username*', 'Password*']);
    expect(within(form).getByText('required')).toBeTruthy();
    expect(screen.getByRole('heading', { level: 1, name: 'Sign in' }).className).toContain(
      'text-page-title',
    );
  });

  it('forced password change', async () => {
    await renderPage(ChangePasswordPage);
    const form = formOf('Change password');
    expect(labelsOf(form)).toEqual([
      'Current password*',
      'New password*',
      'Repeat the new password*',
    ]);
    expect(within(form).getByText('required')).toBeTruthy();
  });

  it('invitation', async () => {
    window.location.hash = '#tok';
    await renderPage(InvitePage);
    const form = formOf('Create my account');
    expect(labelsOf(form)).toEqual(['Username*', 'Password*', 'Repeat the new password*']);
    expect(within(form).getByText('required')).toBeTruthy();
  });

  it('recovery request and redemption', async () => {
    const { unmount } = await renderPage(RecoverPage);
    expect(labelsOf(formOf('Send link'))).toEqual(['Username*']);
    expect(within(formOf('Send link')).getByText('required')).toBeTruthy();
    unmount();
    window.location.hash = '#tok';
    await renderPage(RecoverPage);
    expect(labelsOf(formOf('Reset'))).toEqual(['Password*']);
  });

  it('password dialog, with the code when the second factor is on', async () => {
    const apply = vi.fn().mockResolvedValue(null);
    await renderPage(() => (
      <PasswordConfirmDialog open items={['x']} code onApply={apply} onClose={() => {}} />
    ));
    const dialog = screen.getByRole('dialog');
    const form = within(dialog).getByRole('button', { name: 'Apply changes' }).closest('form');
    expect(labelsOf(form as HTMLElement)).toEqual([
      'Password*',
      'Code from your authenticator app*',
    ]);
    expect(within(dialog).getByText('required')).toBeTruthy();
    fireEvent.change(within(dialog).getByLabelText('Password*'), { target: { value: 'pw' } });
    fireEvent.change(within(dialog).getByLabelText('Code from your authenticator app*'), {
      target: { value: '123456' },
    });
    fireEvent.submit(form as HTMLElement);
    await vi.waitFor(() => expect(apply).toHaveBeenCalledWith('pw', '123456'));
  });

  it('own assignments in the table of a page', async () => {
    vi.spyOn(api, 'GET').mockReturnValue(new Promise(() => {}) as never);
    await renderPage(ProfileAssignmentsPage, [
      [ownAssignmentsKey, { admin_areas: [], assignments: [], invites: [] }],
    ]);
    expect(screen.getByText('You have no assignments.').className).toContain('text-body');
  });
});
