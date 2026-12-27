// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from '@tanstack/react-router';
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { api } from '@/api/client';
import { browserLanguage } from '@/i18n';
import { Button } from '@/components/ui/button';
import { AuthFrame, FormError } from '@/components/AuthFrame';
import { Field } from '@/components/layout/Field';
import { RequiredLegend } from '@/components/layout/RequiredLegend';
import { PasswordInput } from '@/components/PasswordInput';
import { Input } from '@/components/ui/input';
import { useText } from '@/lib/message';

// takeToken reads the token from the fragment once and removes it from
// the address bar: a fragment never reaches a server, and the token goes
// only in the body of the redemption (revision 2.4 candidate 23).
let taken: string | undefined;
function takeToken(): string {
  if (taken === undefined || window.location.hash) {
    taken = decodeURIComponent(window.location.hash.replace(/^#/, ''));
    if (taken) {
      window.history.replaceState(null, '', window.location.pathname + window.location.search);
    }
  }
  return taken;
}

// InvitePage redeems an invitation with an own pseudonym and password
// (D-046, UI-008).
export function InvitePage() {
  const { t } = useTranslation();
  const [token] = useState(takeToken);
  const [error, setError] = useText();
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState(false);

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const f = new FormData(e.currentTarget);
    const pw = String(f.get('password'));
    if (pw.length < 12 || pw.length > 128) return setError((t) => t('password.length'));
    if (pw !== String(f.get('repeat'))) return setError((t) => t('password.mismatch'));
    setBusy(true);
    setError();
    const r = await api.POST('/invites/redeem', {
      body: {
        token,
        pseudonym: String(f.get('pseudonym')).trim(),
        password: pw,
        language: browserLanguage(),
      },
    });
    setBusy(false);
    if (r.response.ok) return setDone(true);
    const s = r.response.status;
    setError((t) => t(s === 404 ? 'invite.expired' : s === 503 ? 'login.busy' : 'invite.rejected'));
  }

  return (
    <AuthFrame
      title={t('invite.title')}
      description={!done && token ? t('invite.explain') : undefined}
    >
      {done ? (
        <>
          <p role="status" className="text-body">
            {t('invite.done')}
          </p>
          <Link to="/login" className="tap self-start text-body text-accent underline">
            {t('login.submit')}
          </Link>
        </>
      ) : !token ? (
        <FormError text={t('invite.noToken')} />
      ) : (
        <form className="flex flex-col gap-stack" onSubmit={submit}>
          <Field label={t('login.pseudonym')} required>
            {(c) => (
              <Input {...c} name="pseudonym" autoComplete="username" required maxLength={64} />
            )}
          </Field>
          <Field label={t('login.password')} required>
            {(c) => <PasswordInput {...c} name="password" autoComplete="new-password" required />}
          </Field>
          <Field label={t('password.repeat')} required>
            {(c) => <PasswordInput {...c} name="repeat" autoComplete="new-password" required />}
          </Field>
          <RequiredLegend />
          <FormError text={error} />
          <Button type="submit" className="w-full" disabled={busy}>
            {t('invite.submit')}
          </Button>
        </form>
      )}
    </AuthFrame>
  );
}
