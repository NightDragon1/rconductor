// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import { renderPage, setLanguage, unmarked } from '@/test/render';
import { SmtpPanel } from './SmtpPanel';

const key = ['settings', 'smtp'];
const setup = {
  host: 'mail.example.org',
  port: 587,
  encryption: 'starttls',
  username: 'mailer',
  password_set: true,
  password_state: 'set',
  from: 'panel@example.org',
  version: '3',
};

const cert = {
  subject: 'CN=Home Lab Root CA',
  issuer: 'CN=Home Lab Root CA',
  sha256:
    '3F:A1:0C:77:12:9B:E4:55:D0:6A:2B:91:C8:4E:0F:73:AA:19:62:B5:7D:E3:08:4C:91:5A:66:2E:C0:F1:B8:47',
  not_after: '2027-06-30T12:00:00Z',
};

afterEach(() => vi.restoreAllMocks());

describe('SMTP setup (NFR-017)', () => {
  it('shows the password only as set and hides user and password without TLS', async () => {
    setLanguage('en');
    await renderPage(SmtpPanel, [[key, setup]]);
    const panel = screen.getByRole('region', { name: 'Mail (SMTP)' });
    const pw = within(panel).getByLabelText('Password') as HTMLInputElement;
    expect(pw.value).toBe('');
    expect(pw.placeholder).toBe('set; type to replace');
    fireEvent.change(within(panel).getByRole('combobox', { name: 'Encryption' }), {
      target: { value: 'none' },
    });
    expect(within(panel).queryByLabelText('Password')).toBeNull();
    expect(within(panel).queryByLabelText('User')).toBeNull();
    expect(panel.textContent).toContain(
      'Without encryption the panel sends no user and no password.',
    );
  });

  it('tells a password it cannot read and how to set it again (NFR-017)', async () => {
    setLanguage('en');
    await renderPage(SmtpPanel, [[key, { ...setup, password_state: 'unreadable' }]]);
    const panel = screen.getByRole('region', { name: 'Mail (SMTP)' });
    const pw = within(panel).getByLabelText('Password') as HTMLInputElement;
    expect(pw.placeholder).toBe('set, but not readable');
    expect(panel.textContent).toContain('Enter the password again and save.');
  });

  it('shows no hint for a readable or missing password', async () => {
    setLanguage('en');
    await renderPage(SmtpPanel, [[key, { ...setup, password_set: false, password_state: 'none' }]]);
    const panel = screen.getByRole('region', { name: 'Mail (SMTP)' });
    expect((within(panel).getByLabelText('Password') as HTMLInputElement).placeholder).toBe(
      'not set',
    );
    expect(panel.textContent).not.toContain('cannot be read');
  });

  it('names only the category of a failed test mail', async () => {
    setLanguage('en');
    const post = vi.spyOn(api, 'POST').mockResolvedValue({
      data: { ok: false, category: 'tls' },
      response: new Response(null, { status: 200 }),
    } as never);
    await renderPage(SmtpPanel, [[key, setup]]);
    fireEvent.click(screen.getByRole('button', { name: 'Send a test mail' }));
    const dialog = screen.getByRole('dialog');
    fireEvent.change(within(dialog).getByRole('textbox', { name: 'Recipient' }), {
      target: { value: ' someone@example.com ' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Send' }));
    await waitFor(() =>
      expect(within(dialog).getByRole('status').textContent).toBe(
        'Not sent: no secure connection (STARTTLS missing or certificate not trusted).',
      ),
    );
    expect(post).toHaveBeenCalledWith('/settings/smtp/test', {
      body: { to: 'someone@example.com' },
    });
  });

  it('names the issuer of an untrusted certificate and the port without STARTTLS (FB-2)', async () => {
    setLanguage('en');
    const post = vi.spyOn(api, 'POST').mockResolvedValueOnce({
      data: { ok: false, category: 'untrusted', cert: { ...cert, issuer: 'CN=Home Lab Root CA' } },
      response: new Response(null, { status: 200 }),
    } as never);
    await renderPage(SmtpPanel, [[key, setup]]);
    fireEvent.click(screen.getByRole('button', { name: 'Send a test mail' }));
    const dialog = screen.getByRole('dialog');
    fireEvent.change(within(dialog).getByRole('textbox', { name: 'Recipient' }), {
      target: { value: 'someone@example.com' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Send' }));
    await waitFor(() =>
      expect(within(dialog).getByRole('status').textContent).toBe(
        'Certificate not trusted: issued by CN=Home Lab Root CA, which is not trusted. Upload the root CA above.',
      ),
    );
    post.mockResolvedValueOnce({
      data: { ok: false, category: 'no_starttls', port: 2525 },
      response: new Response(null, { status: 200 }),
    } as never);
    fireEvent.click(within(dialog).getByRole('button', { name: 'Send' }));
    await waitFor(() =>
      expect(within(dialog).getByRole('status').textContent).toBe(
        'The server does not offer STARTTLS on port 2525.',
      ),
    );
  });

  it('greys out the fields of the trust options not chosen (FB-2)', async () => {
    setLanguage('en');
    await renderPage(SmtpPanel, [[key, { ...setup, trust: 'public' }]]);
    const trust = screen.getByRole('group', { name: "Trust the server's certificate" });
    expect(trust.textContent).toContain('a certificate from its own CA');
    expect((within(trust).getByLabelText('Public CA') as HTMLInputElement).checked).toBe(true);
    const off = (el: HTMLElement) => (el as HTMLInputElement | HTMLButtonElement).disabled;
    const file = within(trust).getByLabelText('Root CA file (PEM)');
    const url = within(trust).getByLabelText('URL of the root CA');
    const fetchButton = within(trust).getByRole('button', { name: 'Fetch' });
    const probe = within(trust).getByRole('button', { name: "Show the server's certificate" });
    expect([off(file), off(url), off(fetchButton), off(probe)]).toEqual([true, true, true, true]);
    fireEvent.click(within(trust).getByLabelText('Root CA from URL'));
    expect([off(file), off(url), off(probe)]).toEqual([true, false, true]);
    fireEvent.click(within(trust).getByLabelText('Accept an unknown certificate'));
    expect([off(file), off(url), off(probe)]).toEqual([true, true, false]);
    expect(trust.textContent).toContain(
      'Less safe: compare the fingerprint with the one on your mail server.',
    );
  });

  it('shows the stored CA with subject, fingerprint and end of validity (FB-2)', async () => {
    setLanguage('en');
    await renderPage(SmtpPanel, [[key, { ...setup, trust: 'ca', ca: cert }]]);
    const trust = screen.getByRole('group', { name: "Trust the server's certificate" });
    expect((within(trust).getByLabelText('Upload root CA') as HTMLInputElement).checked).toBe(true);
    expect(trust.textContent).toContain('CN=Home Lab Root CA');
    expect(trust.textContent).toContain(cert.sha256);
    expect(trust.textContent).toContain('2027');
  });

  it('fetches a root CA from a URL, shows its fingerprint and stores it once confirmed (FB-2)', async () => {
    setLanguage('en');
    const pem = '-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n';
    const post = vi.spyOn(api, 'POST').mockResolvedValue({
      data: { pem, cert },
      response: new Response(null, { status: 200 }),
    } as never);
    const put = vi.spyOn(api, 'PUT').mockResolvedValue({
      data: { ...setup, ca: cert },
      response: new Response(null, { status: 200 }),
    } as never);
    await renderPage(SmtpPanel, [[key, { ...setup, trust: 'public' }]]);
    const trust = screen.getByRole('group', { name: "Trust the server's certificate" });
    fireEvent.click(within(trust).getByLabelText('Root CA from URL'));
    fireEvent.change(within(trust).getByLabelText('URL of the root CA'), {
      target: { value: ' https://ca.example.org/root.pem ' },
    });
    fireEvent.click(within(trust).getByRole('button', { name: 'Fetch' }));
    await waitFor(() => expect(trust.textContent).toContain(cert.sha256));
    expect(post).toHaveBeenCalledWith('/settings/smtp/ca/fetch', {
      body: { url: 'https://ca.example.org/root.pem' },
    });
    expect(put).not.toHaveBeenCalled();
    fireEvent.click(within(trust).getByRole('button', { name: 'Trust this CA' }));
    await waitFor(() =>
      expect(put).toHaveBeenCalledWith('/settings/smtp/ca', {
        body: { pem, sha256: cert.sha256 },
      }),
    );
  });

  // FB-16: storing a root CA with the upload or URL option also saves
  // trust ca, so the page never shows a trust that is not stored.
  it('saves trust ca with an uploaded root CA, and the page shows the stored trust (FB-16)', async () => {
    setLanguage('en');
    const pem = '-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n';
    const stored = { ...setup, trust: 'pin', pin_sha256: 'AA:BB', ca: cert, version: '4' };
    const put = vi.spyOn(api, 'PUT').mockImplementation(((path: string) =>
      Promise.resolve({
        data: path === '/settings/smtp/ca' ? stored : { ...stored, trust: 'ca', version: '5' },
        response: new Response(null, { status: 200 }),
      })) as never);
    const { qc } = await renderPage(SmtpPanel, [
      [key, { ...setup, trust: 'pin', pin_sha256: 'AA:BB' }],
    ]);
    const trust = screen.getByRole('group', { name: "Trust the server's certificate" });
    fireEvent.click(within(trust).getByLabelText('Upload root CA'));
    fireEvent.change(within(trust).getByLabelText('Root CA file (PEM)'), {
      target: { files: [new File([pem], 'root.pem')] },
    });
    await waitFor(() =>
      expect(put).toHaveBeenCalledWith('/settings/smtp', {
        params: { header: { 'If-Match': '4' } },
        body: { trust: 'ca' },
      }),
    );
    expect(put).toHaveBeenNthCalledWith(1, '/settings/smtp/ca', { body: { pem } });
    await waitFor(() => expect(qc.getQueryData(key)).toMatchObject({ trust: 'ca' }));
    expect((within(trust).getByLabelText('Upload root CA') as HTMLInputElement).checked).toBe(true);
    // Nothing is left unsaved: Save is off and the test mail is on.
    expect((screen.getByRole('button', { name: 'Save' }) as HTMLButtonElement).disabled).toBe(true);
    expect(
      (screen.getByRole('button', { name: 'Send a test mail' }) as HTMLButtonElement).disabled,
    ).toBe(false);
  });

  it('stores a root CA without a second save when trust is already ca (FB-16)', async () => {
    setLanguage('en');
    const pem = '-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n';
    const put = vi.spyOn(api, 'PUT').mockResolvedValue({
      data: { ...setup, trust: 'ca', ca: cert, version: '4' },
      response: new Response(null, { status: 200 }),
    } as never);
    await renderPage(SmtpPanel, [[key, { ...setup, trust: 'ca', ca: cert }]]);
    const trust = screen.getByRole('group', { name: "Trust the server's certificate" });
    fireEvent.change(within(trust).getByLabelText('Root CA file (PEM)'), {
      target: { files: [new File([pem], 'root.pem')] },
    });
    await waitFor(() => expect(trust.textContent).toContain('stored'));
    expect(put).toHaveBeenCalledTimes(1);
  });

  it('shows the fingerprint of an unknown certificate and pins it once confirmed (FB-2)', async () => {
    setLanguage('en');
    const post = vi.spyOn(api, 'POST').mockResolvedValue({
      data: { ok: false, category: 'pin_missing', cert },
      response: new Response(null, { status: 200 }),
    } as never);
    const put = vi.spyOn(api, 'PUT').mockResolvedValue({
      data: { ...setup, trust: 'pin', pin_sha256: cert.sha256, version: '4' },
      response: new Response(null, { status: 200 }),
    } as never);
    await renderPage(SmtpPanel, [[key, { ...setup, trust: 'pin' }]]);
    const trust = screen.getByRole('group', { name: "Trust the server's certificate" });
    fireEvent.click(within(trust).getByRole('button', { name: "Show the server's certificate" }));
    await waitFor(() => expect(trust.textContent).toContain(cert.sha256));
    expect(post).toHaveBeenCalledWith('/settings/smtp/probe', {});
    expect(trust.textContent).toContain('No certificate is pinned yet.');
    fireEvent.click(within(trust).getByRole('button', { name: 'Trust this certificate' }));
    await waitFor(() =>
      expect(put).toHaveBeenCalledWith('/settings/smtp', {
        params: { header: { 'If-Match': '3' } },
        body: { trust: 'pin', pin_sha256: cert.sha256 },
      }),
    );
  });

  it('warns when the certificate differs from the pin (FB-2)', async () => {
    setLanguage('en');
    vi.spyOn(api, 'POST').mockResolvedValue({
      data: { ok: false, category: 'pin_mismatch', cert },
      response: new Response(null, { status: 200 }),
    } as never);
    await renderPage(SmtpPanel, [[key, { ...setup, trust: 'pin', pin_sha256: 'AA:BB' }]]);
    const trust = screen.getByRole('group', { name: "Trust the server's certificate" });
    expect(trust.textContent).toContain('AA:BB');
    fireEvent.click(within(trust).getByRole('button', { name: "Show the server's certificate" }));
    await waitFor(() =>
      expect(trust.textContent).toContain("The server's certificate is not the pinned one."),
    );
    expect(trust.textContent).toContain(cert.sha256);
  });

  it('has no text outside the language files (NFR-007)', async () => {
    setLanguage('xx');
    const { container } = await renderPage(SmtpPanel, [[key, setup]]);
    // The * of a required field is a mark, not a text.
    expect(unmarked(container).filter((s) => s !== '*')).toEqual([]);
  });

  // Required fields carry a red * and aria-required; each form explains
  // the * once (FB-14).
  it('marks the required fields of the setup and the test mail', async () => {
    setLanguage('en');
    await renderPage(SmtpPanel, [[key, setup]]);
    const panel = screen.getByRole('region', { name: 'Mail (SMTP)' });
    const required = (field: HTMLElement) => {
      expect(field.getAttribute('aria-required')).toBe('true');
      const star = within(field.parentElement as HTMLElement).getByText('*');
      expect(star.className).toContain('text-danger');
    };
    required(within(panel).getByRole('textbox', { name: 'SMTP host' }));
    required(within(panel).getByRole('textbox', { name: 'Port' }));
    required(within(panel).getByRole('combobox', { name: 'Encryption' }));
    for (const name of ['Sender address', 'User'])
      expect(within(panel).getByRole('textbox', { name }).hasAttribute('aria-required')).toBe(
        false,
      );
    expect(panel.textContent).toContain('*required');
    fireEvent.click(screen.getByRole('button', { name: 'Send a test mail' }));
    const dialog = screen.getByRole('dialog');
    required(within(dialog).getByRole('textbox', { name: 'Recipient' }));
    expect(dialog.textContent).toContain('*required');
  });
});
