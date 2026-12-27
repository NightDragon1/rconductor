// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQueryClient } from '@tanstack/react-query';
import { X } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api, must } from '@/api/client';
import { managedUsersKey, outcome, patchUser, type User } from '@/api/users';
import { zoneAssignmentsKey } from '@/api/zones';
import { OwnedObjects } from '@/pages/admin/OwnedObjects';
import { ConfirmDialog } from '@/components/ConfirmDialog';
import { CopyButton } from '@/components/CopyButton';
import { ActionBar } from '@/components/layout/ActionBar';
import { Button } from '@/components/ui/button';
import { useReveal } from '@/lib/phone';
import { useUndo } from '@/lib/undo';
import { reasonText } from '@/lib/admin';
import { UserZones } from './UserZones';
import { formatDateTime } from '@/lib/datetime';
import { useNote, type Say } from '@/lib/message';

// UserPanel shows a managed user beside the list (Design 6.1, 9.6): the
// assignments per zone and the actions on the account. Only what the
// caller's role offers is shown; the backend decides (CLAUDE.md). On a
// phone it reads; locking, unlocking and ending sessions stay, each behind
// a dialog (revision 2.4 candidate 26).
export function UserPanel({
  user,
  callerRole,
  readOnly = false,
  onClose,
}: {
  user: User;
  callerRole?: string;
  readOnly?: boolean;
  onClose: () => void;
}) {
  const { t, i18n } = useTranslation();
  const qc = useQueryClient();
  const { saved } = useUndo();
  const [confirm, setConfirm] = useState<
    'reset' | 'remove' | 'lock' | 'unlock' | 'sessions' | 'factor' | null
  >(null);
  const panel = useReveal<HTMLElement>();
  const [message, setMessage] = useNote();
  const [temp, setTemp] = useState('');
  const tempRef = useRef<HTMLParagraphElement>(null);

  const refresh = () => {
    void qc.invalidateQueries({ queryKey: managedUsersKey });
    void qc.invalidateQueries({ queryKey: zoneAssignmentsKey });
  };
  const report = async (run: () => Promise<unknown>, done: Say) => {
    const r = await outcome(user.id, run);
    setMessage(r.ok ? { ok: true, text: done } : { ok: false, text: (t) => reasonText(t, r) });
    refresh();
  };
  // The version of the last read or write goes along as If-Match
  // (ROLE-019); a write in this panel moves it on for the next one.
  const version = useRef(user.version);
  useEffect(() => {
    version.current = user.version;
  }, [user.version]);
  const patch = (body: { disabled?: boolean }) => async () => {
    const u = await patchUser(user.id, version.current, body);
    version.current = u.version ?? version.current;
    return u;
  };

  // Locking asks, also as the Undo of an unlock.
  const unlock = async () => {
    const r = await outcome(user.id, patch({ disabled: false }));
    setMessage(
      r.ok
        ? { ok: true, text: (t) => t('admin.saved') }
        : { ok: false, text: (t) => reasonText(t, r) },
    );
    refresh();
    if (r.ok)
      saved(
        (t) => t('admin.undo.unlocked', { name: user.pseudonym }),
        () => setConfirm('lock'),
      );
  };

  const endSessions = () =>
    report(
      async () =>
        must(await api.DELETE('/users/{id}/sessions', { params: { path: { id: user.id } } })),
      (t) => t('admin.sessionsEnded'),
    );

  return (
    <aside
      ref={panel}
      aria-label={t('admin.panel', { name: user.pseudonym })}
      className="flex w-full flex-col gap-stack rounded-lg border border-border bg-surface p-card xl:w-96"
    >
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <h2 className="wrap-anywhere md:truncate font-mono text-section-title font-semibold">
            <bdi>{user.pseudonym}</bdi>
          </h2>
          <p className="text-hint text-muted">
            {t('admin.created', { time: formatDateTime(user.created_at, i18n.language) })}
            {user.last_login_at &&
              ` · ${t('admin.lastLogin', { time: formatDateTime(user.last_login_at, i18n.language) })}`}
          </p>
        </div>
        <Button variant="quiet" size="sm" aria-label={t('admin.closePanel')} onClick={onClose}>
          <X aria-hidden className="size-4" />
        </Button>
      </div>

      {(user.first_name || user.last_name || Object.keys(user.contacts).length > 0) && (
        <dl className="text-body">
          {(
            [
              ['admin.firstName', user.first_name],
              ['admin.lastName', user.last_name],
            ] as const
          ).map(
            ([label, name]) =>
              name && (
                <div key={label} className="flex justify-between gap-3">
                  <dt className="text-muted">{t(label)}</dt>
                  <dd>
                    <bdi>{name}</bdi>
                  </dd>
                </div>
              ),
          )}
          {Object.entries(user.contacts).map(([k, v]) => (
            <div key={k} className="flex justify-between gap-3">
              <dt className="text-muted">
                <bdi>{k}</bdi>
              </dt>
              <dd>
                <bdi>{v}</bdi>
              </dd>
            </div>
          ))}
        </dl>
      )}

      <UserZones user={user} rconAdmin={callerRole === 'rcon_admin'} readOnly={readOnly} />

      {temp && (
        <div className="flex flex-col gap-1 rounded-md border border-warn p-3">
          <p className="text-body">{t('admin.tempPassword')}</p>
          <p ref={tempRef} className="font-mono">
            {temp}
          </p>
          <CopyButton text={temp} target={tempRef} label={t('admin.copyPassword')} />
        </div>
      )}
      {message && (
        <p role="status" className={message.ok ? 'text-body text-ok' : 'text-body text-danger'}>
          {message.text}
        </p>
      )}

      {/* Of the second factor and the address only on/off (AUTH-008). */}
      <dl className="flex flex-wrap gap-x-5 gap-y-1 text-body">
        <div className="flex gap-1">
          <dt className="text-muted">{t('admin.factor')}</dt>
          <dd>{t(user.totp_enabled ? 'admin.factorOn' : 'admin.factorOff')}</dd>
        </div>
        <div className="flex gap-1">
          <dt className="text-muted">{t('admin.recoveryMail')}</dt>
          <dd>{t(user.email_set ? 'admin.mailSet' : 'admin.mailNone')}</dd>
        </div>
      </dl>

      <label className="flex items-center justify-between gap-3 rounded-md border border-border p-3 text-body">
        <span className="font-medium">{t('admin.locked')}</span>
        <input
          type="checkbox"
          role="switch"
          className="size-5 max-md:size-11"
          checked={user.disabled}
          onChange={() => {
            if (!user.disabled) setConfirm('lock');
            else if (readOnly) setConfirm('unlock');
            else void unlock();
          }}
        />
      </label>

      <ActionBar>
        <Button
          variant="secondary"
          size="sm"
          onClick={() => (readOnly ? setConfirm('sessions') : void endSessions())}
        >
          {t('admin.endSessions')}
        </Button>
        {!readOnly && !user.is_emergency && user.totp_enabled && (
          <Button variant="secondary" size="sm" onClick={() => setConfirm('factor')}>
            {t('admin.resetFactor')}
          </Button>
        )}
        {!readOnly && !user.is_emergency && (
          <Button variant="secondary" size="sm" onClick={() => setConfirm('reset')}>
            {t('admin.resetPassword')}
          </Button>
        )}
        {!readOnly && (
          <Button variant="danger" size="sm" onClick={() => setConfirm('remove')}>
            {t('admin.remove')}
          </Button>
        )}
      </ActionBar>

      <ConfirmDialog
        open={confirm === 'lock'}
        title={t('admin.lockTitle', { name: user.pseudonym })}
        text={t('admin.lockText')}
        action={t('admin.lock')}
        onClose={() => setConfirm(null)}
        onConfirm={() => {
          setConfirm(null);
          void report(patch({ disabled: true }), (t) => t('admin.saved'));
        }}
      />
      <ConfirmDialog
        open={confirm === 'unlock'}
        danger={false}
        title={t('admin.unlockTitle', { name: user.pseudonym })}
        text={t('admin.unlockText')}
        action={t('admin.unlock')}
        onClose={() => setConfirm(null)}
        onConfirm={() => {
          setConfirm(null);
          void report(patch({ disabled: false }), (t) => t('admin.saved'));
        }}
      />
      <ConfirmDialog
        open={confirm === 'sessions'}
        title={t('admin.sessionsTitle', { name: user.pseudonym })}
        text={t('admin.sessionsText')}
        action={t('admin.endSessions')}
        onClose={() => setConfirm(null)}
        onConfirm={() => {
          setConfirm(null);
          void endSessions();
        }}
      />

      <ConfirmDialog
        open={confirm === 'reset'}
        title={t('admin.resetTitle', { name: user.pseudonym })}
        text={t('admin.resetText')}
        action={t('admin.resetPassword')}
        onClose={() => setConfirm(null)}
        onConfirm={() => {
          setConfirm(null);
          void report(
            async () => {
              const r = must(
                await api.POST('/users/{id}/password-reset', { params: { path: { id: user.id } } }),
              );
              setTemp(r.password);
            },
            (t) => t('admin.resetDone'),
          );
        }}
      />
      <ConfirmDialog
        open={confirm === 'factor'}
        title={t('admin.resetFactorTitle', { name: user.pseudonym })}
        text={t('admin.resetFactorText')}
        action={t('admin.resetFactor')}
        onClose={() => setConfirm(null)}
        onConfirm={() => {
          setConfirm(null);
          void report(
            async () => {
              const r = await api.DELETE('/users/{id}/second-factor', {
                params: { path: { id: user.id } },
              });
              if (!r.response.ok) must(r);
            },
            (t) => t('admin.resetFactorDone'),
          );
        }}
      />
      <ConfirmDialog
        open={confirm === 'remove'}
        title={t('admin.removeTitle', { count: 1 })}
        text={t('admin.removeText')}
        action={t('admin.remove')}
        onClose={() => setConfirm(null)}
        onConfirm={() => {
          setConfirm(null);
          void report(
            async () =>
              must(await api.DELETE('/users/{id}', { params: { path: { id: user.id } } })),
            (t) => t('admin.removed'),
          ).then(onClose);
        }}
      >
        <OwnedObjects ids={[user.id]} />
      </ConfirmDialog>
    </aside>
  );
}
