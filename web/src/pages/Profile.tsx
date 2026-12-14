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
import { reasonText } from '@/lib/admin';
import { dateTime } from '@/lib/format';
import { ProfileSecondFactor } from './ProfileSecondFactor';
import { PageHeader } from '@/components/PageHeader';
import { ProfileTabs } from './ProfileAssignments';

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

// ProfilePage is the own profile (AUTH-009, D-212): one block of account
// details saved together, the password, the second factor. Who sees what
// is decided by the backend.
export function ProfilePage() {
  const { t, i18n } = useTranslation();
  const qc = useQueryClient();
  const { data: session } = useSession();
  const me = useQuery({ queryKey: meKey, queryFn: async () => must(await api.GET('/me')) });
  const [username, setUsername] = useState<string | null>(null);
  const [realName, setRealName] = useState<string | null>(null);
  const [email, setEmail] = useState<string | null>(null);
  const [contacts, setContacts] = useState<[string, string][] | null>(null);
  const [picture, setPicture] = useState<Picture>(null);
  const [asking, setAsking] = useState(false);
  // editedAt is when the username was edited, for the date of the next change.
  const [editedAt, setEditedAt] = useState(0);
  const [info, setInfo] = useState<Message>(null);
  const [pending, setPending] = useState<Message>(null);
  const [pw, setPw] = useState<Message>(null);
  const [avatarAt, setAvatarAt] = useState(() => Date.now());
  const file = useRef<HTMLInputElement>(null);
  const avatarURL = useApiImage(
    me.data?.has_avatar && session ? `/users/${session.user.id}/avatar?v=${avatarAt}` : null,
  );
  const ids = {
    user: useId(),
    name: useId(),
    mail: useId(),
    file: useId(),
    cur: useId(),
    next: useId(),
    again: useId(),
  };
  useEffect(
    () => () => void (picture && picture !== 'remove' && URL.revokeObjectURL(picture.url)),
    [picture],
  );

  const m = me.data;
  const lng = i18n.language;
  const savedRows = Object.entries(m?.contacts ?? {});
  const rows = contacts ?? savedRows;
  const cleanRows = (r: [string, string][]) =>
    JSON.stringify(
      r.filter(([k, v]) => k.trim() && v.trim()).map(([k, v]) => [k.trim(), v.trim()]),
    );
  const changed = {
    username: username !== null && username.trim() !== (m?.pseudonym ?? ''),
    realName: realName !== null && realName.trim() !== (m?.real_name ?? ''),
    email: email !== null && email.trim() !== (m?.email ?? ''),
    contacts: contacts !== null && cleanRows(contacts) !== cleanRows(savedRows),
    picture: picture !== null,
  };
  const count = Object.values(changed).filter(Boolean).length;

  const discard = () => {
    setUsername(null);
    setRealName(null);
    setEmail(null);
    setContacts(null);
    setPicture(null);
    if (file.current) file.current.value = '';
  };

  // The interval of the own username is known only from a change before.
  const after = m?.pseudonym_change_after;
  const interval =
    m?.pseudonym_changed_at && after
      ? new Date(after).getTime() - new Date(m.pseudonym_changed_at).getTime()
      : null;
  const locked = !!m?.is_emergency || !!after;

  // save writes the fields in one PATCH, with the password if the address
  // changes (D-213), and the picture only after it (D-219). It returns
  // the cause of a refusal for the dialog.
  const save = async (password?: string, code?: string): Promise<string | null> => {
    const body: Record<string, unknown> = {};
    if (changed.username) body.pseudonym = (username ?? '').trim();
    if (changed.realName) body.real_name = (realName ?? '').trim();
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
          setInfo({ ok: false, text: t('profile.mailFailed', { email: (email ?? '').trim() }) });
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
    if (changed.username) await qc.invalidateQueries({ queryKey: sessionKey });
    return null;
  };

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (count === 0) return;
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
                : t(status === 503 ? 'profile.resendFailed' : 'admin.reason.other'),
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
    const f = new FormData(e.currentTarget);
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
    if (r.response.ok) e.currentTarget.reset();
  };

  const shownPicture = picture === 'remove' ? null : picture ? picture.url : avatarURL;
  const emailItem = email?.trim() ? t('profile.needNewEmail') : t('profile.needNoEmail');

  return (
    <div className="flex max-w-2xl flex-col gap-5">
      <PageHeader title={t('nav.profile')} description={t('profile.explain')} />
      <ProfileTabs current="profile" />

      <form
        onSubmit={submit}
        aria-label={t('profile.details')}
        className="flex flex-col gap-3 rounded-lg border border-border bg-surface p-4"
      >
        <h2 className="font-semibold">{t('profile.details')}</h2>
        <p className="text-sm text-muted">{t('profile.whoSees')}</p>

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
            id={ids.file}
            ref={file}
            type="file"
            aria-label={t('profile.choosePicture')}
            className="sr-only"
            accept="image/png,image/jpeg"
            onChange={(e) => {
              const f = e.target.files?.[0];
              if (f) setPicture({ file: f, url: URL.createObjectURL(f) });
            }}
          />
          <Button type="button" variant="outline" size="sm" onClick={() => file.current?.click()}>
            {t('profile.changePicture')}
          </Button>
          {((m?.has_avatar && picture !== 'remove') || (picture && picture !== 'remove')) && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => setPicture(m?.has_avatar ? 'remove' : null)}
            >
              {t('profile.removePicture')}
            </Button>
          )}
        </div>

        <label htmlFor={ids.user} className="text-sm text-muted">
          {t('profile.username')}
        </label>
        <Input
          id={ids.user}
          value={username ?? m?.pseudonym ?? ''}
          maxLength={32}
          disabled={locked}
          onChange={(e) => {
            setUsername(e.target.value);
            setEditedAt(Date.now());
          }}
        />
        {after && m?.pseudonym_changed_at && (
          <p className="text-sm text-muted">
            {t('profile.usernameLocked', {
              changed: dateTime(lng, m.pseudonym_changed_at),
              next: dateTime(lng, after),
            })}
          </p>
        )}
        {changed.username && (
          <p className="text-sm text-muted">
            {interval
              ? t('profile.usernameWas', {
                  old: m?.pseudonym,
                  next: dateTime(lng, new Date(editedAt + interval).toISOString()),
                })
              : t('profile.usernameWasLater', { old: m?.pseudonym })}
          </p>
        )}

        <label htmlFor={ids.name} className="text-sm text-muted">
          {t('profile.realName')}
        </label>
        <Input
          id={ids.name}
          value={realName ?? m?.real_name ?? ''}
          maxLength={64}
          onChange={(e) => setRealName(e.target.value)}
        />

        <label htmlFor={ids.mail} className="text-sm text-muted">
          {t('profile.email')}
        </label>
        <Input
          id={ids.mail}
          type="email"
          maxLength={254}
          value={email ?? m?.email ?? ''}
          onChange={(e) => setEmail(e.target.value)}
        />
        <p className="text-sm text-muted">{t('profile.emailHint')}</p>
        {m?.pending_email && (
          <section
            aria-label={t('profile.pending')}
            className="flex flex-col gap-2 rounded-md border border-border p-3"
          >
            <h3 className="text-sm font-semibold">{t('profile.pending')}</h3>
            <p className="text-sm">
              {t(m.email ? 'profile.pendingText' : 'profile.pendingTextNone', {
                email: m.pending_email,
                old: m.email,
                until: m.pending_expires_at ? dateTime(lng, m.pending_expires_at) : '',
              })}
            </p>
            <div className="flex gap-2">
              <Button type="button" variant="outline" size="sm" onClick={() => void resend()}>
                {t('profile.resend')}
              </Button>
              <Button type="button" variant="outline" size="sm" onClick={() => void cancelChange()}>
                {t('profile.cancelChange')}
              </Button>
            </div>
            <Note m={pending} />
          </section>
        )}

        <h3 className="text-sm text-muted">{t('profile.contacts')}</h3>
        {rows.map(([k, v], i) => (
          <div key={i} className="grid grid-cols-[10rem_1fr_auto] gap-2">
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
              variant="ghost"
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
          variant="outline"
          size="sm"
          className="self-start"
          onClick={() => setContacts([...rows, ['', '']])}
        >
          {t('profile.addContact')}
        </Button>
        <Note m={info} />
        <div className="flex items-center gap-2">
          <Button type="button" variant="ghost" disabled={count === 0} onClick={discard}>
            {t('profile.discard')}
          </Button>
          <Button type="submit" disabled={count === 0}>
            {t('profile.save')}
          </Button>
          {count > 0 && (
            <span className="text-sm text-muted">{t('profile.unsaved', { count })}</span>
          )}
        </div>
      </form>
      <PasswordConfirmDialog
        open={asking}
        items={[emailItem]}
        others={count > 1}
        code={!!m?.totp_enabled}
        onApply={save}
        onClose={() => setAsking(false)}
      />

      <form
        onSubmit={changePw}
        aria-label={t('password.submit')}
        className="flex flex-col gap-3 rounded-lg border border-border bg-surface p-4"
      >
        <h2 className="font-semibold">{t('password.submit')}</h2>
        <p className="text-sm text-muted">{t('profile.passwordHint')}</p>
        <label htmlFor={ids.cur} className="text-sm text-muted">
          {t('password.current')}
        </label>
        <PasswordInput id={ids.cur} name="current" autoComplete="current-password" required />
        <label htmlFor={ids.next} className="text-sm text-muted">
          {t('password.new')}
        </label>
        <PasswordInput id={ids.next} name="next" autoComplete="new-password" required />
        <label htmlFor={ids.again} className="text-sm text-muted">
          {t('password.repeat')}
        </label>
        <PasswordInput id={ids.again} name="again" autoComplete="new-password" required />
        <Note m={pw} />
        <Button type="submit" className="self-start">
          {t('password.submit')}
        </Button>
      </form>
      <ProfileSecondFactor />
    </div>
  );
}
