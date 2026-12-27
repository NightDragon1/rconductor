// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQueryClient } from '@tanstack/react-query';
import { useNavigate } from '@tanstack/react-router';
import { type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { api } from '@/api/client';
import { sessionKey } from '@/api/session';
import { Button } from '@/components/ui/button';
import { AuthFrame, FormError } from '@/components/AuthFrame';
import { Field } from '@/components/layout/Field';
import { RequiredLegend } from '@/components/layout/RequiredLegend';
import { PasswordInput } from '@/components/PasswordInput';
import { useText } from '@/lib/message';

// ChangePasswordPage is the only page while a password change is forced
// (AUTH-010); it also serves the voluntary change.
export function ChangePasswordPage() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [error, setError] = useText();

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const f = new FormData(e.currentTarget);
    const next = String(f.get('new'));
    if (next !== String(f.get('repeat'))) return setError((t) => t('password.mismatch'));
    if ([...next].length < 12 || [...next].length > 128)
      return setError((t) => t('password.length'));
    const r = await api.POST('/me/password', {
      body: { current_password: String(f.get('current')), new_password: next },
    });
    if (!r.response.ok) return setError((t) => t('password.failed'));
    await qc.invalidateQueries({ queryKey: sessionKey });
    await navigate({ to: '/' });
  }

  return (
    <AuthFrame title={t('password.title')} description={t('password.explain')}>
      <form className="flex flex-col gap-stack" onSubmit={submit}>
        {(['current', 'new', 'repeat'] as const).map((name) => (
          <Field key={name} label={t(`password.${name}`)} required>
            {(c) => (
              <PasswordInput
                {...c}
                name={name}
                required
                autoComplete={name === 'current' ? 'current-password' : 'new-password'}
              />
            )}
          </Field>
        ))}
        <RequiredLegend />
        <FormError text={error} />
        <Button type="submit" className="w-full">
          {t('password.submit')}
        </Button>
      </form>
    </AuthFrame>
  );
}
