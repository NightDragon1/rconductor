// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { X } from 'lucide-react';
import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { api, apiBase, ApiError, must, requestHeader } from '@/api/client';
import { meKey } from '@/api/me';
import { useApiImage } from '@/lib/apiImage';
import { sessionKey, useSession } from '@/api/session';
import { Button } from '@/components/ui/button';
import { PasswordInput } from '@/components/PasswordInput';
import { PasswordConfirmDialog } from '@/components/PasswordConfirmDialog';
import { confirmProblem } from '@/lib/confirmProblem';
import { Input } from '@/components/ui/input';
import { ActionBar } from '@/components/layout/ActionBar';
import { Field } from '@/components/layout/Field';
import { RequiredLegend } from '@/components/layout/RequiredLegend';
import { Section } from '@/components/layout/Section';
import { languages } from '@/i18n';
import { reasonText } from '@/lib/admin';
import { ProfileSecondFactor } from './ProfileSecondFactor';
import { PageHeader } from '@/components/PageHeader';
import { ProfileTabs } from './ProfileAssignments';
import { formatDateTime } from '@/lib/datetime';

type Message = { ok: boolean; text: string } | null;

function Note({ m }: { m: Message }) {
  if (!m) return null;
  return (
    <p
      role={m.ok ? 'status' : 'alert'}
      className={m.ok ? 'text-sm text-ok' : 'text-sm text-danger'}
    >
      {m.text}
    </p>
  );
}

// Picture is a change of the picture that waits for Save changes (D-219).
type Picture = { file: File; url: string } | 'remove' | null;

function problemOf(e: unknown) {
  return e instanceof ApiError ? { reason: e.problem?.reason, detail: e.problem?.detail } : {};
}

// A failed mail is 503 with its category at the end of the detail
// (D-231). Only time-out and refusal are worth another try; any other
// category means the mail setup is wrong (FB-16, D-260). The category
// itself is never shown.
const retryable = ['timeout', 'rejected'];
const mailSetupWrong = (detail?: string) => {
  const category = /: ([a-z_]+)$/m.exec(detail ?? '')?.[1];
  return category !== undefined && !retryable.includes(category);
};

// ProfilePage is the own profile (AUTH-009, D-212): one block of account
// details saved together, the password, the second factor. Who sees what
// is decided by the backend.
export function ProfilePage() {
  const { t, i18n } = useTranslation();
  const qc = useQueryClient();
  const { data: session } = useSession();
  const me = useQuery({ queryKey: meKey, queryFn: async () => must(await api.GET('/me')) });
  const [username, setUsername] = useState<string | null>(null);
  const [firstName, setFirstName] = useState<string | null>(null);
  const [lastName, setLastName] = useState<string | null>(null);
  const [email, setEmail] = useState<string | null>(null);
  const [contacts, setContacts] = useState<[string, string][] | null>(null);
  const [language, setLanguage] = useState<string | null>(null);
  const [picture, setPicture] = useState<Picture>(null);
  const [asking, setAsking] = useState(false);
  // missing names the required fields left empty at the last save.
  const [missing, setMissing] = useState({ username: false, email: false });
  const [info, setInfo] = useState<Message>(null);
  const [pending, setPending] = useState<Message>(null);
  const [pw, setPw] = useState<Message>(null);
  const [avatarAt, setAvatarAt] = useState(() => Date.now());
  const file = useRef<HTMLInputElement>(null);
  const avatarURL = useApiImage(
    me.data?.has_avatar && session ? `/users/${session.user.id}/avatar?v=${avatarAt}` : null,
  );
  const fileId = useId();
  useEffect(
    () => () => void (picture && picture !== 'remove' && URL.revokeObjectURL(picture.url)),
    [picture],
  );

  const m = me.data;
  const savedRows = Object.entries(m?.contacts ?? {});
  const rows = contacts ?? savedRows;
  const cleanRows = (r: [string, string][]) =>
    JSON.stringify(
      r.filter(([k, v]) => k.trim() && v.trim()).map(([k, v]) => [k.trim(), v.trim()]),
    );
  const changed = {
    username: username !== null && username.trim() !== (m?.pseudonym ?? ''),
    firstName: firstName !== null && firstName.trim() !== (m?.first_name ?? ''),
    lastName: lastName !== null && lastName.trim() !== (m?.last_name ?? ''),
    email: email !== null && email.trim() !== (m?.email ?? ''),
    contacts: contacts !== null && cleanRows(contacts) !== cleanRows(savedRows),
    language: language !== null && language !== (m?.language ?? i18n.language),
    picture: picture !== null,
  };
  const count = Object.values(changed).filter(Boolean).length;

  const discard = () => {
    setUsername(null);
    setFirstName(null);
    setLastName(null);
    setMissing({ username: false, email: false });
    setEmail(null);
    setContacts(null);
    setLanguage(null);
    setPicture(null);
    if (file.current) file.current.value = '';
  };

  // The interval of the own username comes with the profile (D-214); the
  // hint stands only during the lock (FB-12, owner 15.12.2026).
  const after = m?.pseudonym_change_after;
  const interval = (m?.pseudonym_change_interval ?? 0) * 1000;
  const locked = !!m?.is_emergency || !!after;
  const usernameHint =
    after && interval > 0
      ? `${t('profile.usernameEvery', { count: Math.round(interval / 86_400_000) })} ${t(
          'profile.usernameNext',
          { next: formatDateTime(after, i18n.language) },
        )}`
      : undefined;

  // save writes the fields in one PATCH, with the password if the address
  // changes (D-213), and the picture only after it (D-219). It returns
  // the cause of a refusal for the dialog.
  const save = async (password?: string, code?: string): Promise<string | null> => {
    const body: Record<string, unknown> = {};
    if (changed.username) body.pseudonym = (username ?? '').trim();
    if (changed.firstName) body.first_name = (firstName ?? '').trim();
    if (changed.lastName) body.last_name = (lastName ?? '').trim();
    if (changed.language) body.language = language;
    if (changed.contacts)
      body.contacts = Object.fromEntries(JSON.parse(cleanRows(rows)) as [string, string][]);
    if (changed.email) {
      body.email = (email ?? '').trim();
      body.password = password;
      if (m?.totp_enabled) body.code = code;
    }
    if (Object.keys(body).length > 0) {
      try {
        must(await api.PATCH('/me', { body }));
      } catch (e) {
        const cause = confirmProblem(t, e);
        if (cause && changed.email) return cause;
        setAsking(false);
        const p = problemOf(e);
        if (e instanceof ApiError && e.status === 503 && changed.email) {
          // The rest is saved; the mail did not go out (FB-8).
          const key = mailSetupWrong(p.detail) ? 'profile.mailSetup' : 'profile.mailFailed';
          setInfo({ ok: false, text: t(key, { email: (email ?? '').trim() }) });
          discard();
        } else {
          setInfo({ ok: false, text: cause ?? reasonText(t, p) });
        }
        await qc.invalidateQueries({ queryKey: meKey });
        return null;
      }
    }
    setAsking(false);
    let picked = true;
    if (picture === 'remove') {
      picked = (await api.DELETE('/me/avatar')).response.ok;
    } else if (picture) {
      const r = await fetch(`${apiBase()}/me/avatar`, {
        method: 'PUT',
        body: picture.file,
        headers: {
          ...requestHeader,
          'Content-Type': picture.file.type || 'application/octet-stream',
        },
        credentials: 'same-origin',
      });
      picked = r.ok;
    }
    setInfo(
      picked
        ? { ok: true, text: t('profile.saved') }
        : { ok: false, text: t('profile.pictureRefused') },
    );
    discard();
    setAvatarAt(Date.now());
    await qc.invalidateQueries({ queryKey: meKey });
    if (changed.username || changed.language) await qc.invalidateQueries({ queryKey: sessionKey });
    return null;
  };

  const submit = () => {
    if (count === 0) return;
    // Username and email address are required (FB-12); an empty one is
    // named at its field and nothing goes out.
    const empty = {
      username: changed.username && !(username ?? '').trim(),
      email: changed.email && !(email ?? '').trim(),
    };
    setMissing(empty);
    if (empty.username || empty.email) return;
    if (changed.email) setAsking(true);
    else void save();
  };

  const resend = async () => {
    const r = await api.POST('/me/email/resend');
    const status = r.response.status;
    setPending(
      r.response.ok
        ? { ok: true, text: t('profile.resent', { email: m?.pending_email }) }
        : {
            ok: false,
            text:
              status === 429
                ? t('passwordConfirm.tooMany', {
                    count: Math.max(
                      1,
                      Math.ceil(Number(r.response.headers.get('Retry-After') || 60) / 60),
                    ),
                  })
                : t(
                    status !== 503
                      ? 'admin.reason.other'
                      : mailSetupWrong((r.error as { detail?: string } | undefined)?.detail)
                        ? 'profile.resendSetup'
                        : 'profile.resendFailed',
                  ),
          },
    );
    await qc.invalidateQueries({ queryKey: meKey });
  };
  const cancelChange = async () => {
    await api.DELETE('/me/email/pending');
    setPending(null);
    await qc.invalidateQueries({ queryKey: meKey });
  };

  const changePw = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const form = e.currentTarget;
    const f = new FormData(form);
    const next = String(f.get('next'));
    if (next.length < 12 || next.length > 128)
      return setPw({ ok: false, text: t('password.length') });
    if (next !== String(f.get('again'))) return setPw({ ok: false, text: t('password.mismatch') });
    const r = await api.POST('/me/password', {
      body: { current_password: String(f.get('current')), new_password: next },
    });
    setPw(
      r.response.ok
        ? { ok: true, text: t('profile.passwordChanged') }
        : { ok: false, text: t('password.failed') },
    );
    if (r.response.ok) form.reset();
  };

  const shownPicture = picture === 'remove' ? null : picture ? picture.url : avatarURL;

  return (
    <div className="flex max-w-form flex-col gap-section">
      <PageHeader
        title={t('nav.profile')}
        description={t('profile.explain')}
        tabs={<ProfileTabs current="profile" />}
      />

      <Section title={t('profile.details')} description={t('profile.whoSees')}>
        <div className="flex items-center gap-3">
          {shownPicture ? (
            <img
              src={shownPicture}
              alt={t('profile.pictureAlt')}
              className="size-24 rounded-full object-cover"
            />
          ) : (
            <span className="size-24 rounded-full bg-border" aria-hidden />
          )}
          <input
            id={fileId}
            ref={file}
            type="file"
            aria-label={t('profile.choosePicture')}
            className="hidden"
            accept="image/png,image/jpeg"
            onChange={(e) => {
              const f = e.target.files?.[0];
              if (f) setPicture({ file: f, url: URL.createObjectURL(f) });
            }}
          />
          <Button type="button" variant="secondary" size="sm" onClick={() => file.current?.click()}>
            {t('profile.changePicture')}
          </Button>
          {((m?.has_avatar && picture !== 'remove') || (picture && picture !== 'remove')) && (
            <Button
              type="button"
              variant="secondary"
              size="sm"
              onClick={() => setPicture(m?.has_avatar ? 'remove' : null)}
            >
              {t('profile.removePicture')}
            </Button>
          )}
        </div>

        <Field
          label={t('profile.username')}
          required
          width="short"
          hint={usernameHint}
          error={missing.username ? t('profile.required') : undefined}
        >
          {(c) => (
            <Input
              {...c}
              value={username ?? m?.pseudonym ?? ''}
              maxLength={32}
              disabled={locked}
              onChange={(e) => setUsername(e.target.value)}
            />
          )}
        </Field>
        <Field label={t('profile.firstName')} width="short">
          {(c) => (
            <Input
              {...c}
              value={firstName ?? m?.first_name ?? ''}
              maxLength={64}
              autoComplete="given-name"
              onChange={(e) => setFirstName(e.target.value)}
            />
          )}
        </Field>
        <Field label={t('profile.lastName')} width="short">
          {(c) => (
            <Input
              {...c}
              value={lastName ?? m?.last_name ?? ''}
              maxLength={64}
              autoComplete="family-name"
              onChange={(e) => setLastName(e.target.value)}
            />
          )}
        </Field>
        <Field
          label={t('profile.email')}
          required
          width="long"
          hint={t('profile.emailHint')}
          error={missing.email ? t('profile.required') : undefined}
        >
          {(c) => (
            <Input
              {...c}
              type="email"
              maxLength={254}
              autoComplete="email"
              value={email ?? m?.email ?? ''}
              onChange={(e) => setEmail(e.target.value)}
            />
          )}
        </Field>
        <Field label={t('profile.language')} width="short">
          {(c) => (
            <select
              {...c}
              className="h-11 rounded-md border border-control bg-surface px-2 text-base"
              value={language ?? m?.language ?? i18n.language}
              onChange={(e) => setLanguage(e.target.value)}
            >
              {languages.map((l) => (
                <option key={l.code} value={l.code} lang={l.code}>
                  {l.name}
                </option>
              ))}
            </select>
          )}
        </Field>
        {m?.pending_email && (
          <section
            aria-label={t('profile.pending')}
            className="flex flex-col gap-2 rounded-md border border-border p-3"
          >
            <h3 className="text-body font-semibold">{t('profile.pending')}</h3>
            <p className="text-body">
              {t(m.email ? 'profile.pendingText' : 'profile.pendingTextNone', {
                email: m.pending_email,
                old: m.email,
                until: m.pending_expires_at
                  ? formatDateTime(m.pending_expires_at, i18n.language)
                  : '',
              })}
            </p>
            <div className="flex gap-2">
              <Button type="button" variant="secondary" size="sm" onClick={() => void resend()}>
                {t('profile.resend')}
              </Button>
              <Button
                type="button"
                variant="secondary"
                size="sm"
                onClick={() => void cancelChange()}
              >
                {t('profile.cancelChange')}
              </Button>
            </div>
            <Note m={pending} />
          </section>
        )}

        <div className="flex flex-col gap-field">
          <h3 className="text-body font-medium">{t('profile.contacts')}</h3>
          {rows.map(([k, v], i) => (
            <div key={i} className="grid max-w-field-long grid-cols-[8rem_1fr_auto] gap-2">
              <Input
                aria-label={t('profile.contactKind')}
                value={k}
                list="contact-kinds"
                onChange={(e) =>
                  setContacts(rows.map((x, j) => (j === i ? [e.target.value, x[1]] : x)))
                }
              />
              <Input
                aria-label={t('profile.contactValue')}
                value={v}
                onChange={(e) =>
                  setContacts(rows.map((x, j) => (j === i ? [x[0], e.target.value] : x)))
                }
              />
              <Button
                type="button"
                variant="quiet"
                size="sm"
                aria-label={t('admin.removeItem', { name: k })}
                onClick={() => setContacts(rows.filter((_, j) => j !== i))}
              >
                <X aria-hidden className="size-4" />
              </Button>
            </div>
          ))}
          <datalist id="contact-kinds">
            <option value="telegram" />
            <option value="whatsapp" />
            <option value="discord" />
          </datalist>
          <Button
            type="button"
            variant="secondary"
            size="sm"
            className="self-start"
            onClick={() => setContacts([...rows, ['', '']])}
          >
            {t('profile.addContact')}
          </Button>
        </div>
        <RequiredLegend />
        <Note m={info} />
        <ActionBar changes={count} onDiscard={discard} onSave={submit} busy={asking} />
      </Section>
      <PasswordConfirmDialog
        open={asking}
        items={[t('profile.needNewEmail')]}
        others={count > 1}
        code={!!m?.totp_enabled}
        onApply={save}
        onClose={() => setAsking(false)}
      />

      <Section title={t('profile.password')} description={t('profile.passwordHint')}>
        <form
          onSubmit={(e) => void changePw(e)}
          aria-label={t('password.submit')}
          className="flex flex-col gap-stack"
        >
          <Field label={t('password.current')} required width="short">
            {(c) => (
              <PasswordInput {...c} name="current" autoComplete="current-password" required />
            )}
          </Field>
          <Field label={t('password.new')} required width="short">
            {(c) => <PasswordInput {...c} name="next" autoComplete="new-password" required />}
          </Field>
          <Field label={t('password.repeat')} required width="short">
            {(c) => <PasswordInput {...c} name="again" autoComplete="new-password" required />}
          </Field>
          <RequiredLegend />
          <Note m={pw} />
          <ActionBar>
            <Button type="submit">{t('password.submit')}</Button>
          </ActionBar>
        </form>
      </Section>
      <ProfileSecondFactor />
    </div>
  );
}
