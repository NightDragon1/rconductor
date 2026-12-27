// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQueryClient } from '@tanstack/react-query';
import { Link, useNavigate } from '@tanstack/react-router';
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { aboutKey, useAbout, webUrl } from '@/api/about';
import { api } from '@/api/client';
import { sessionKey } from '@/api/session';
import { Button } from '@/components/ui/button';
import { AuthFrame, FormError } from '@/components/AuthFrame';
import { Field } from '@/components/layout/Field';
import { RequiredLegend } from '@/components/layout/RequiredLegend';
import { Logo } from '@/components/Logo';
import { PasswordInput } from '@/components/PasswordInput';
import { Input } from '@/components/ui/input';
import { useText } from '@/lib/message';

export function LoginPage() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [error, setError] = useText();
  const [busy, setBusy] = useState(false);
  // code is set once the password was right and the second factor follows
  // (AUTH-008).
  const [code, setCode] = useState(false);

  async function done(
    data: { must_change_password: boolean; totp_setup_required: boolean } | undefined,
  ) {
    qc.setQueryData(sessionKey, data);
    // An answer of an earlier session (another role) does not show again
    // (UI-024).
    qc.removeQueries({ queryKey: aboutKey().slice(0, 1) });
    await navigate({
      to: data?.must_change_password
        ? '/change-password'
        : data?.totp_setup_required
          ? '/setup-second-factor'
          : '/',
    });
  }

  async function submitCode(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setBusy(true);
    setError();
    const r = await api.POST('/auth/login/totp', {
      body: { code: String(new FormData(e.currentTarget).get('code')) },
    });
    setBusy(false);
    if (!r.response.ok) {
      const s = r.response.status;
      if (s === 429 || (s === 401 && r.error?.code !== 'auth.code_wrong')) setCode(false);
      setError((t) =>
        t(
          s === 429
            ? 'login.locked'
            : s === 401 && r.error?.code !== 'auth.code_wrong'
              ? 'login.again'
              : 'login.codeFailed',
        ),
      );
      return;
    }
    await done(r.data);
  }

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const f = new FormData(e.currentTarget);
    setBusy(true);
    setError();
    const r = await api.POST('/auth/login', {
      body: { pseudonym: String(f.get('pseudonym')), password: String(f.get('password')) },
    });
    setBusy(false);
    if (!r.response.ok) {
      const s = r.response.status;
      setError((t) => t(s === 429 ? 'login.locked' : s === 503 ? 'login.busy' : 'login.failed'));
      return;
    }
    if (r.response.status === 202) {
      setCode(true);
      return;
    }
    await done(r.data as { must_change_password: boolean; totp_setup_required: boolean });
  }

  if (code) {
    return (
      <AuthFrame
        title={t('login.codeTitle')}
        description={t('login.codeExplain')}
        above={<Logo />}
        below={<AboutLine />}
      >
        <form className="flex flex-col gap-stack" onSubmit={(e) => void submitCode(e)}>
          <Field label={t('twofactor.code')} required>
            {(c) => (
              <Input
                {...c}
                name="code"
                inputMode="numeric"
                autoComplete="one-time-code"
                maxLength={16}
                autoFocus
                required
              />
            )}
          </Field>
          <RequiredLegend />
          <FormError text={error} />
          <Button type="submit" className="w-full" disabled={busy}>
            {t('login.submit')}
          </Button>
        </form>
        <Link to="/recover" className="tap self-start text-body underline">
          {t('login.lostFactor')}
        </Link>
      </AuthFrame>
    );
  }

  return (
    <AuthFrame title={t('login.title')} above={<Logo />} below={<AboutLine />}>
      <form className="flex flex-col gap-stack" onSubmit={submit}>
        <Field label={t('login.pseudonym')} required>
          {(c) => <Input {...c} name="pseudonym" autoComplete="username" required />}
        </Field>
        <Field label={t('login.password')} required>
          {(c) => <PasswordInput {...c} name="password" autoComplete="current-password" required />}
        </Field>
        <RequiredLegend />
        <FormError text={error} />
        <Button type="submit" className="w-full" disabled={busy}>
          {t('login.submit')}
        </Button>
      </form>
    </AuthFrame>
  );
}

// AboutLine names version and license below the sign-in (UI-024); the
// panel answers GET /about without a session.
export function AboutLine() {
  const { t } = useTranslation();
  const { data } = useAbout();
  if (!data) return null;
  const repo = webUrl(data.repo_url);
  return (
    <p className="text-center text-hint text-muted">
      {t('about.line', { name: data.name, version: data.version, license: data.license })}{' '}
      {repo ? (
        <a
          href={repo}
          target="_blank"
          rel="noopener noreferrer"
          className="tap underline underline-offset-2"
        >
          {t('about.github')}
        </a>
      ) : (
        t('about.github')
      )}
    </p>
  );
}
