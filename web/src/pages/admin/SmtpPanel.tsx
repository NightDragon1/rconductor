// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { api, ApiError, must, putVersioned } from '@/api/client';
import type { components } from '@/api/schema';
import { PasswordInput } from '@/components/PasswordInput';
import { ActionBar } from '@/components/layout/ActionBar';
import { Field } from '@/components/layout/Field';
import { RequiredLegend } from '@/components/layout/RequiredLegend';
import { Section } from '@/components/layout/Section';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { reasonText } from '@/lib/admin';
import { usePhone } from '@/lib/phone';
import { TrustSection } from './SmtpPanelTrust';
import { choiceOf, failText, trustOf, type Choice, type TestResult } from './SmtpPanelTrustLib';
import { useNote } from '@/lib/message';

type SMTP = components['schemas']['SMTPSettings'];
type Encryption = SMTP['encryption'];
const smtpKey = ['settings', 'smtp'] as const;

interface Draft {
  host: string;
  port: string;
  encryption: Encryption;
  username: string;
  password: string;
  from: string;
  trust: Choice;
}

const draftOf = (s: SMTP): Draft => ({
  host: s.host,
  port: String(s.port),
  encryption: s.encryption,
  username: s.username,
  password: '',
  from: s.from,
  trust: choiceOf(s),
});

// SmtpPanel sets up the SMTP server of the panel and sends a test mail
// (NFR-017). The password is write-only: the panel only says whether one
// is set. User and password need STARTTLS or SSL; the backend checks
// everything again. Read-only on a phone (UI-012).
export function SmtpPanel() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const readOnly = usePhone();
  const smtp = useQuery({
    queryKey: smtpKey,
    queryFn: async () => must(await api.GET('/settings/smtp')),
  });
  const [draft, setDraft] = useState<Draft | null>(null);
  const [removePassword, setRemovePassword] = useState(false);
  const [message, setMessage] = useNote();
  const [testOpen, setTestOpen] = useState(false);
  // seen is the last certificate a test mail or probe showed (FB-2).
  const [seen, setSeen] = useState<TestResult | null>(null);
  if (!smtp.data) {
    return smtp.isPending ? null : <p className="text-danger">{t('app.error')}</p>;
  }
  const d = draft ?? draftOf(smtp.data);
  const set = (patch: Partial<Draft>) => {
    setDraft({ ...d, ...patch });
    setMessage(null);
  };
  const tls = d.encryption !== 'none';

  const save = async (e: FormEvent) => {
    e.preventDefault();
    const body: components['schemas']['SMTPSettingsInput'] = {
      host: d.host.trim(),
      port: Number(d.port),
      encryption: d.encryption,
      username: tls ? d.username : '',
      from: d.from.trim(),
      trust: trustOf(d.trust),
    };
    if (d.password !== '') body.password = d.password;
    else if (removePassword || !tls) body.password = '';
    const r = await putVersioned('/settings/smtp', smtp.data.version, body);
    if (r.error !== undefined || !r.response.ok) {
      const problem = r.error as { reason?: string; detail?: string } | undefined;
      setMessage({
        ok: false,
        text: (t) =>
          problem?.reason === 'conflict' ? t('admin.conflict') : reasonText(t, problem),
      });
      if (problem?.reason === 'conflict') void qc.invalidateQueries({ queryKey: smtpKey });
      return;
    }
    setDraft(null);
    setRemovePassword(false);
    qc.setQueryData(smtpKey, r.data);
    setMessage({ ok: true, text: (t) => t('admin.saved') });
    // A first pin needs the server's fingerprint: show it right away.
    if (r.data.trust === 'pin' && !r.data.pin_sha256) {
      try {
        setSeen(must(await api.POST('/settings/smtp/probe', {})));
      } catch {
        // the button of the trust section asks again
      }
    }
  };
  // A trust saved by the trust section is the stored one: the draft takes
  // it over and goes when nothing else is left unsaved (FB-16).
  const saved = (s: SMTP) => {
    qc.setQueryData(smtpKey, s);
    setDraft((cur) => {
      if (cur === null) return null;
      const next = { ...cur, trust: trustOf(cur.trust) === s.trust ? cur.trust : choiceOf(s) };
      const fresh = draftOf(s);
      const same = (Object.keys(fresh) as (keyof Draft)[]).every(
        (k) => k === 'trust' || next[k] === fresh[k],
      );
      return same ? null : next;
    });
  };

  return (
    <Section title={t('smtp.title')} description={t('smtp.explain')} className="max-w-form">
      <form onSubmit={(e) => void save(e)} className="grid gap-stack sm:grid-cols-2">
        <Field label={t('smtp.host')} required>
          {(c) => (
            <Input
              {...c}
              value={d.host}
              maxLength={253}
              disabled={readOnly}
              onChange={(e) => set({ host: e.target.value })}
            />
          )}
        </Field>
        <Field label={t('smtp.port')} required>
          {(c) => (
            <Input
              {...c}
              inputMode="numeric"
              value={d.port}
              disabled={readOnly}
              onChange={(e) => set({ port: e.target.value })}
            />
          )}
        </Field>
        <Field label={t('smtp.encryption')} required>
          {(c) => (
            <select
              {...c}
              className="min-h-9 rounded-md border border-control bg-surface px-2 max-md:min-h-11"
              value={d.encryption}
              disabled={readOnly}
              onChange={(e) => set({ encryption: e.target.value as Encryption })}
            >
              <option value="starttls">{t('smtp.mode.starttls')}</option>
              <option value="ssl">{t('smtp.mode.ssl')}</option>
              <option value="none">{t('smtp.mode.none')}</option>
            </select>
          )}
        </Field>
        <Field label={t('smtp.from')}>
          {(c) => (
            <Input
              {...c}
              type="email"
              value={d.from}
              maxLength={254}
              disabled={readOnly}
              onChange={(e) => set({ from: e.target.value })}
            />
          )}
        </Field>
        {tls ? (
          <>
            <Field label={t('smtp.username')}>
              {(c) => (
                <Input
                  {...c}
                  value={d.username}
                  maxLength={256}
                  autoComplete="off"
                  disabled={readOnly}
                  onChange={(e) => set({ username: e.target.value })}
                />
              )}
            </Field>
            <div className="flex flex-col gap-field">
              <Field
                label={t('smtp.password')}
                hint={
                  smtp.data.password_state === 'unreadable' && (
                    <span role="status" className="text-warn">
                      {t('smtp.passwordUnreadableHint')}
                    </span>
                  )
                }
              >
                {(c) => (
                  <PasswordInput
                    {...c}
                    value={d.password}
                    maxLength={512}
                    autoComplete="new-password"
                    placeholder={
                      smtp.data.password_state === 'unreadable'
                        ? t('smtp.passwordUnreadable')
                        : smtp.data.password_set
                          ? t('smtp.passwordSet')
                          : t('smtp.passwordNone')
                    }
                    disabled={readOnly}
                    onChange={(e) => set({ password: e.target.value })}
                  />
                )}
              </Field>
              {smtp.data.password_set && !readOnly && (
                <label className="flex items-center gap-2 text-body text-muted">
                  <input
                    type="checkbox"
                    checked={removePassword}
                    onChange={(e) => setRemovePassword(e.target.checked)}
                  />
                  {t('smtp.removePassword')}
                </label>
              )}
            </div>
          </>
        ) : (
          <p className="text-body text-warn sm:col-span-2">{t('smtp.noTLS')}</p>
        )}
        {tls && (
          <TrustSection
            smtp={smtp.data}
            choice={d.trust}
            onChoice={(c) => set({ trust: c })}
            readOnly={readOnly}
            seen={seen}
            onSeen={setSeen}
            onSaved={saved}
          />
        )}
        {!readOnly && (
          <div className="flex flex-col gap-stack sm:col-span-2">
            <RequiredLegend />
            <ActionBar>
              <Button
                type="button"
                variant="secondary"
                disabled={draft !== null || !smtp.data.host || !smtp.data.from}
                onClick={() => setTestOpen(true)}
              >
                {t('smtp.test')}
              </Button>
              <Button type="submit" disabled={draft === null && !removePassword}>
                {t('admin.save')}
              </Button>
            </ActionBar>
          </div>
        )}
      </form>
      <p role="status" className={message?.ok ? 'text-body text-ok' : 'text-body text-danger'}>
        {message?.text}
      </p>
      <TestDialog
        open={testOpen}
        onClose={() => setTestOpen(false)}
        onResult={(r) => r.cert && setSeen(r)}
      />
    </Section>
  );
}

// TestDialog sends the fixed test mail to a recipient typed in and shows
// the result; a failure names only its category (NFR-017).
function TestDialog({
  open,
  onClose,
  onResult,
}: {
  open: boolean;
  onClose: () => void;
  onResult: (r: TestResult) => void;
}) {
  const { t } = useTranslation();
  const [to, setTo] = useState('');
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useNote();
  const send = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setResult(null);
    try {
      const r = must(await api.POST('/settings/smtp/test', { body: { to: to.trim() } }));
      onResult(r);
      setResult(
        r.ok
          ? { ok: true, text: (t) => t('smtp.sent') }
          : { ok: false, text: (t) => failText(t, r) },
      );
    } catch (err) {
      const reason = err instanceof ApiError ? err.problem?.reason : undefined;
      setResult({
        ok: false,
        text: (t) =>
          reason === 'rate_limited'
            ? t('smtp.rateLimited')
            : reasonText(t, err instanceof ApiError ? err.problem : undefined),
      });
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogTitle>{t('smtp.testTitle')}</DialogTitle>
        <DialogDescription>{t('smtp.testText')}</DialogDescription>
        <form onSubmit={(e) => void send(e)} className="flex flex-col gap-3">
          <Field label={t('smtp.to')} required>
            {(c) => (
              <Input
                {...c}
                type="email"
                required
                maxLength={254}
                value={to}
                onChange={(e) => setTo(e.target.value)}
              />
            )}
          </Field>
          <RequiredLegend />
          <p role="status" className={result?.ok ? 'text-body text-ok' : 'text-body text-danger'}>
            {result?.text}
          </p>
          <ActionBar>
            <DialogClose asChild>
              <Button type="button" variant="quiet">
                {t('actions.cancel')}
              </Button>
            </DialogClose>
            <Button type="submit" disabled={busy || to.trim() === ''}>
              {t('smtp.send')}
            </Button>
          </ActionBar>
        </form>
      </DialogContent>
    </Dialog>
  );
}
