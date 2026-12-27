// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from '@tanstack/react-router';
import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api } from '@/api/client';
import type { components } from '@/api/schema';
import { AuthFrame, FormError } from '@/components/AuthFrame';
import { Button } from '@/components/ui/button';
import { formatDateTime } from '@/lib/datetime';
import type { Say } from '@/lib/message';

type Confirmation = components['schemas']['EmailConfirmation'];

type State =
  | { kind: 'loading' }
  | { kind: 'ask'; c: Confirmation }
  | { kind: 'done'; c: Confirmation }
  | { kind: 'gone'; expiredAt?: string }
  | { kind: 'error'; text: Say };

// tokenOf takes the token from the fragment once and removes it from the
// address bar, so that it stays in no history entry.
function tokenOf(): string {
  const token = window.location.hash.replace(/^#/, '');
  if (token)
    history.replaceState(history.state, '', window.location.pathname + window.location.search);
  return token;
}

// ConfirmEmailPage confirms a new mail address from the link of the mail,
// without a session (D-211): opening shows what the link confirms, only
// the button confirms; the token goes to the panel only by POST.
export function ConfirmEmailPage() {
  const { t, i18n } = useTranslation();
  const [token] = useState(tokenOf);
  const [after, setAfter] = useState<State | null>(null);

  const toState = (
    r: { data?: Confirmation; error?: unknown; response: Response },
    ok: 'ask' | 'done',
  ): State => {
    if (r.data && r.response.ok) return { kind: ok, c: r.data };
    if (r.response.status === 410) {
      const g = r.error as { expired_at?: string } | undefined;
      return { kind: 'gone', expiredAt: g?.expired_at };
    }
    const retry = Number(r.response.headers.get('Retry-After'));
    return {
      kind: 'error',
      text: (t) =>
        r.response.status === 429
          ? t('confirmEmail.tooMany', { count: Math.max(1, Math.ceil((retry || 60) / 60)) })
          : t('confirmEmail.failed'),
    };
  };

  // The lookup runs once per token and changes nothing.
  const lookup = useQuery({
    queryKey: ['email-confirmation', token],
    enabled: token !== '',
    retry: false,
    staleTime: Infinity,
    queryFn: async () =>
      toState(await api.POST('/email-confirmations/lookup', { body: { token } }), 'ask'),
  });

  const confirm = async () => {
    try {
      setAfter(
        toState(await api.POST('/email-confirmations/confirm', { body: { token } }), 'done'),
      );
    } catch {
      setAfter({ kind: 'error', text: (t) => t('confirmEmail.failed') });
    }
  };

  const state: State =
    after ??
    (token === ''
      ? { kind: 'gone' }
      : (lookup.data ??
        (lookup.isError
          ? { kind: 'error', text: (t) => t('confirmEmail.failed') }
          : { kind: 'loading' })));
  const title = {
    loading: 'confirmEmail.title',
    ask: 'confirmEmail.title',
    error: 'confirmEmail.title',
    done: 'confirmEmail.doneTitle',
    gone: 'confirmEmail.goneTitle',
  }[state.kind];
  return (
    <AuthFrame title={t(title)} wide>
      {state.kind === 'loading' && (
        <p className="text-body text-muted">{t('confirmEmail.loading')}</p>
      )}
      {state.kind === 'ask' && (
        <>
          <p className="text-section-title font-semibold break-all">{state.c.email}</p>
          <p className="text-body">
            {t('confirmEmail.forAccount', {
              username: state.c.pseudonym,
              until: formatDateTime(state.c.expires_at, i18n.language),
            })}
          </p>
          <Button className="self-start" onClick={() => void confirm()}>
            {t('confirmEmail.confirm')}
          </Button>
          <p className="text-body text-muted">{t('confirmEmail.notYou')}</p>
        </>
      )}
      {state.kind === 'done' && (
        <>
          <p className="text-body">{t('confirmEmail.done', { email: state.c.email })}</p>
          <Link to="/" className="tap self-start text-body underline">
            {t('confirmEmail.toPanel')}
          </Link>
        </>
      )}
      {state.kind === 'gone' && (
        <>
          <p className="text-body">
            {state.expiredAt
              ? t('confirmEmail.goneAt', { at: formatDateTime(state.expiredAt, i18n.language) })
              : t('confirmEmail.gone')}
          </p>
          <p className="text-body text-muted">{t('confirmEmail.newLink')}</p>
          <Link to="/login" className="tap self-start text-body underline">
            {t('confirmEmail.signIn')}
          </Link>
        </>
      )}
      {state.kind === 'error' && <FormError text={state.text(t)} />}
    </AuthFrame>
  );
}
