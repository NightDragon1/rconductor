// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { expect, login, secret, test, rcd } from './fixtures';

// NFR-017 in the interface: the RCON admin saves the SMTP setup and sends a
// test mail; the result names only the category. The stack has no SMTP
// server, so the mail goes to a closed port.
test('SMTP setup and test mail (NFR-017)', async ({ page, state }) => {
  await login(page, 'admin', secret(state, 'admin'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  await page.goto('admin/settings');
  // The mail setup is part of the group System (O8).
  await page
    .getByRole('navigation', { name: 'Settings groups' })
    .getByRole('button', { name: 'System' })
    .click();
  const panel = page.getByRole('region', { name: 'Mail (SMTP)' });
  await panel.getByLabel('SMTP host').fill('127.0.0.1');
  await panel.getByLabel('Port').fill('1');
  await panel.getByLabel('Encryption').selectOption('none');
  await panel.getByLabel('Sender address').fill('panel@example.org');
  await panel.getByRole('button', { name: 'Save' }).click();
  await expect(panel.getByRole('status')).toHaveText('Saved.');

  await panel.getByRole('button', { name: 'Send a test mail' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Recipient').fill('someone@example.com');
  await dialog.getByRole('button', { name: 'Send' }).click();
  await expect(dialog.getByRole('status')).toHaveText(
    'Not sent: the SMTP server could not be reached.',
  );
});

// A root CA of its own for the trust section, no key (FB-16).
const rootCA = [
  '-----BEGIN CERTIFICATE-----',
  'MIIBcTCCARigAwIBAgIUBuOnwtBCjxav0f6GcL58I8YbuZMwCgYIKoZIzj0EAwIw',
  'FjEUMBIGA1UEAwwLRTJFIFJvb3QgQ0EwIBcNMjYxMjE1MjIyMjQ5WhgPMjEyNjEx',
  'MjEyMjIyNDlaMBYxFDASBgNVBAMMC0UyRSBSb290IENBMFkwEwYHKoZIzj0CAQYI',
  'KoZIzj0DAQcDQgAEWvPkGRoNH9QRCPJZKeEwUxNdkiGpKOmVesvqaw1FCtKy2yJ/',
  '1mkzHPzcdfPQezRGgJz0z7kJi3NC6rP+3dGBx6NCMEAwHQYDVR0OBBYEFKJ4y9oo',
  'uJGJfxdxvSzVnOTnJpl1MA8GA1UdEwEB/wQFMAMBAf8wDgYDVR0PAQH/BAQDAgIE',
  'MAoGCCqGSM49BAMCA0cAMEQCIDPDwHP+Sn3w4jv8N4n0PYvQv40rxDqyBHQ3C+y7',
  'FRywAiBfpZDMkybUFlO98d5d51fJqujCiuklyenKsX/B+q9xNw==',
  '-----END CERTIFICATE-----',
].join('\n');

// FB-16: what the trust section shows is the stored trust. A root CA
// stored with the upload option is in use at once; after a reload the
// page shows it; a radio button alone changes nothing stored.
test('the trust shown is the trust stored (FB-16)', async ({ page, state }) => {
  await login(page, 'admin', secret(state, 'admin'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  const open = async () => {
    await page.goto('admin/settings');
    await page
      .getByRole('navigation', { name: 'Settings groups' })
      .getByRole('button', { name: 'System' })
      .click();
    return page.getByRole('region', { name: 'Mail (SMTP)' });
  };
  let panel = await open();
  await panel.getByLabel('SMTP host').fill('127.0.0.1');
  await panel.getByLabel('Port').fill('1');
  await panel.getByLabel('Encryption').selectOption('starttls');
  await panel.getByLabel('Sender address').fill('panel@example.org');
  await panel.getByRole('button', { name: 'Save' }).click();
  await expect(panel.getByRole('status').last()).toHaveText('Saved.');

  const trust = panel.getByRole('group', { name: "Trust the server's certificate" });
  await trust.getByLabel('Upload root CA').check();
  await trust.getByLabel('Root CA file (PEM)').setInputFiles({
    name: 'root.pem',
    mimeType: 'application/x-pem-file',
    buffer: Buffer.from(rootCA),
  });
  await expect(trust.getByRole('status')).toHaveText('Root CA stored and in use.');
  await expect(panel.getByRole('button', { name: 'Save' })).toBeDisabled();
  const stored = await page.request.get('api/v1/settings/smtp', { headers: rcd });
  expect((await stored.json()).trust).toBe('ca');

  // A radio button alone is not stored: a reload shows the stored trust.
  await trust.getByLabel('Accept an unknown certificate').check();
  panel = await open();
  const shown = panel.getByRole('group', { name: "Trust the server's certificate" });
  await expect(shown.getByLabel('Upload root CA')).toBeChecked();
  await expect(shown).toContainText('CN=E2E Root CA');
});

test('a server admin has no SMTP setup (NFR-017)', async ({ page, state }) => {
  await login(page, 'sadmin', secret(state, 'sadmin'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  const r = await page.request.get('api/v1/settings/smtp', { headers: rcd });
  expect(r.status()).toBe(403);
});
