// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from '@tanstack/react-router';
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { api } from '@/api/client';
import { PasswordInput } from '@/components/PasswordInput';
import { Button } from '@/components/ui/button';
import { AuthFrame, FormError } from '@/components/AuthFrame';
import { Field } from '@/components/layout/Field';
import { RequiredLegend } from '@/components/layout/RequiredLegend';
import { Input } from '@/components/ui/input';
import { useText } from '@/lib/message';

// tokenOf reads the recovery token from the URL fragment, which the
// browser never sends to a server (D-046).
function tokenOf(): string {
  return decodeURIComponent(window.location.hash.replace(/^#/, ''));
}

// RecoverPage asks for a recovery link of the second factor, or with the
// token of the link resets it with the password (AUTH-008). The request
// answers alike for everyone; redeeming signs nobody in.
export function RecoverPage() {
  const { t } = useTranslation();
  const [token] = useState(tokenOf);
  const [state, setState] = useState<'form' | 'sent' | 'reset'>('form');
  const [error, setError] = useText();
  const [busy, setBusy] = useState(false);

  const request = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    setBusy(true);
    await api.POST('/auth/recovery', {
      body: { pseudonym: String(new FormData(e.currentTarget).get('pseudonym')) },
    });
    setBusy(false);
    setState('sent');
  };
  const redeem = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    setBusy(true);
    setError();
    const r = await api.POST('/auth/recovery/redeem', {
      body: { token, password: String(new FormData(e.currentTarget).get('password')) },
    });
    setBusy(false);
    if (!r.response.ok) {
      setError((t) => t(r.response.status === 429 ? 'login.locked' : 'recover.failed'));
      return;
    }
    // The token must not stay in the address bar or the history.
    window.history.replaceState(null, '', window.location.pathname);
    setState('reset');
  };

  return (
    <AuthFrame title={t('recover.title')}>
      {state === 'sent' && (
        <p role="status" className="text-body">
          {t('recover.sent')}
        </p>
      )}
      {state === 'reset' && (
        <p role="status" className="text-body">
          {t('recover.done')}
        </p>
      )}
      {state === 'form' && !token && (
        <form className="flex flex-col gap-stack" onSubmit={(e) => void request(e)}>
          <p className="text-body text-muted">{t('recover.explain')}</p>
          <Field label={t('login.pseudonym')} required>
            {(c) => (
              <Input {...c} name="pseudonym" autoComplete="username" maxLength={256} required />
            )}
          </Field>
          <RequiredLegend />
          <Button type="submit" className="w-full" disabled={busy}>
            {t('recover.send')}
          </Button>
        </form>
      )}
      {state === 'form' && token && (
        <form className="flex flex-col gap-stack" onSubmit={(e) => void redeem(e)}>
          <p className="text-body text-muted">{t('recover.redeemExplain')}</p>
          <Field label={t('login.password')} required>
            {(c) => (
              <PasswordInput {...c} name="password" autoComplete="current-password" required />
            )}
          </Field>
          <RequiredLegend />
          <FormError text={error} />
          <Button type="submit" className="w-full" disabled={busy}>
            {t('recover.reset')}
          </Button>
        </form>
      )}
      <Link to="/login" className="tap self-start text-body underline">
        {t('recover.toLogin')}
      </Link>
    </AuthFrame>
  );
}
