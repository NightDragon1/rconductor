// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useState, type ChangeEvent } from 'react';
import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import { api, ApiError, must, putVersioned } from '@/api/client';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { reasonText } from '@/lib/admin';
import { failText, type Cert, type Choice, type SMTP, type TestResult } from './SmtpPanelTrustLib';
import { formatDateTime } from '@/lib/datetime';
import { useNote } from '@/lib/message';

function problemText(t: TFunction, err: unknown) {
  const problem = err instanceof ApiError ? err.problem : undefined;
  return problem?.reason === 'rate_limited' ? t('smtp.rateLimited') : reasonText(t, problem);
}

function CertLines({ cert }: { cert: Cert }) {
  const { t, i18n } = useTranslation();
  const until = formatDateTime(cert.not_after, i18n.language);
  return (
    <ul className="break-all text-hint text-muted">
      <li>{t('smtp.trust.subject', { value: cert.subject })}</li>
      <li>{t('smtp.trust.sha256', { value: cert.sha256 })}</li>
      <li>{t('smtp.trust.notAfter', { value: until })}</li>
    </ul>
  );
}

interface Props {
  smtp: SMTP;
  choice: Choice;
  onChoice: (c: Choice) => void;
  readOnly: boolean;
  // seen is the last result of a test mail or probe with a certificate.
  seen: TestResult | null;
  onSeen: (r: TestResult | null) => void;
  onSaved: (s: SMTP) => void;
}

// TrustSection chooses how the panel trusts the SMTP server's certificate
// (FB-2, D-210, D-217): public CAs, an uploaded root CA, a root CA fetched
// from an https URL and confirmed by its fingerprint, or one certificate
// pinned after its fingerprint was shown. Fields of the options not chosen
// are greyed out; the backend checks everything again.
export function TrustSection({ smtp, choice, onChoice, readOnly, seen, onSeen, onSaved }: Props) {
  const { t } = useTranslation();
  const [url, setUrl] = useState('');
  const [fetched, setFetched] = useState<{ pem: string; cert: Cert } | null>(null);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useNote();

  const run = async (work: () => Promise<void>) => {
    setBusy(true);
    setMessage(null);
    try {
      await work();
    } catch (err) {
      setMessage({ ok: false, text: (t) => problemText(t, err) });
    } finally {
      setBusy(false);
    }
  };
  const storeCA = (pem: string, sha256?: string) =>
    run(async () => {
      const body = sha256 === undefined ? { pem } : { pem, sha256 };
      let s = must(await api.PUT('/settings/smtp/ca', { body }));
      // The CA is stored to be used: trust ca is saved with it, so the
      // page never shows a trust other than the stored one (FB-16).
      if (s.trust !== 'ca')
        s = must(await putVersioned('/settings/smtp', s.version, { trust: 'ca' }));
      onSaved(s);
      setFetched(null);
      setMessage({ ok: true, text: (t) => t('smtp.trust.caStored') });
    });
  const upload = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (file) void file.text().then((pem) => storeCA(pem));
  };
  const fetchCA = () =>
    run(async () => {
      setFetched(must(await api.POST('/settings/smtp/ca/fetch', { body: { url: url.trim() } })));
    });
  const probe = () =>
    run(async () => {
      const r = must(await api.POST('/settings/smtp/probe', {}));
      onSeen(r);
      if (r.ok) setMessage({ ok: true, text: (t) => t('smtp.trust.probeOk') });
    });
  const pin = (sha256: string) =>
    run(async () => {
      const r = await putVersioned('/settings/smtp', smtp.version, {
        trust: 'pin',
        pin_sha256: sha256,
      });
      onSaved(must(r));
      onSeen(null);
      setMessage({ ok: true, text: (t) => t('smtp.trust.pinned') });
    });

  const off = (c: Choice) => readOnly || busy || choice !== c;
  const radio = (c: Choice, label: string) => (
    <label className="flex items-center gap-2 font-medium">
      <input
        type="radio"
        name="smtp-trust"
        value={c}
        checked={choice === c}
        disabled={readOnly}
        onChange={() => {
          onChoice(c);
          setMessage(null);
        }}
      />
      {label}
    </label>
  );
  const pinSeen = seen?.cert && seen.cert.sha256 !== smtp.pin_sha256 ? seen.cert : undefined;

  return (
    <fieldset className="flex flex-col gap-3 text-body sm:col-span-2">
      <legend className="font-semibold">{t('smtp.trust.title')}</legend>
      <p className="text-muted">{t('smtp.trust.explain')}</p>
      {radio('public', t('smtp.trust.public'))}
      <div className="flex flex-col gap-1">
        {radio('upload', t('smtp.trust.upload'))}
        <label className="flex flex-col gap-1 pl-6">
          {t('smtp.trust.file')}
          <Input type="file" accept=".pem,.crt,.cer" disabled={off('upload')} onChange={upload} />
        </label>
        {smtp.ca && (
          <div className="pl-6">
            <p>{t('smtp.trust.caCurrent')}</p>
            <CertLines cert={smtp.ca} />
          </div>
        )}
      </div>
      <div className="flex flex-col gap-1">
        {radio('url', t('smtp.trust.url'))}
        <div className="flex flex-wrap items-end gap-2 pl-6">
          <label className="flex grow flex-col gap-1">
            {t('smtp.trust.urlField')}
            <Input
              type="url"
              maxLength={2048}
              placeholder={t('smtp.trust.urlPlaceholder')}
              value={url}
              disabled={off('url')}
              onChange={(e) => setUrl(e.target.value)}
            />
          </label>
          <Button
            type="button"
            variant="secondary"
            disabled={off('url') || !url.trim().startsWith('https://')}
            onClick={() => void fetchCA()}
          >
            {t('smtp.trust.fetch')}
          </Button>
        </div>
        {fetched && choice === 'url' && (
          <div className="flex flex-col gap-1 pl-6">
            <p>{t('smtp.trust.compare')}</p>
            <CertLines cert={fetched.cert} />
            <Button
              type="button"
              className="self-start"
              disabled={off('url')}
              onClick={() => void storeCA(fetched.pem, fetched.cert.sha256)}
            >
              {t('smtp.trust.confirmCA')}
            </Button>
          </div>
        )}
      </div>
      <div className="flex flex-col gap-1">
        {radio('pin', t('smtp.trust.pin'))}
        <div className="flex flex-col gap-1 pl-6">
          <p className="text-warn">{t('smtp.trust.pinWarn')}</p>
          {smtp.pin_sha256 && (
            <p className="break-all text-hint text-muted">
              {t('smtp.trust.pinnedValue', { value: smtp.pin_sha256 })}
            </p>
          )}
          <Button
            type="button"
            variant="secondary"
            className="self-start"
            disabled={off('pin')}
            onClick={() => void probe()}
          >
            {t('smtp.trust.probe')}
          </Button>
          {seen && !seen.ok && choice === 'pin' && (
            <p className="text-danger">{failText(t, seen)}</p>
          )}
          {pinSeen && choice === 'pin' && (
            <>
              <CertLines cert={pinSeen} />
              <Button
                type="button"
                className="self-start"
                disabled={off('pin')}
                onClick={() => void pin(pinSeen.sha256)}
              >
                {t('smtp.trust.confirmPin')}
              </Button>
            </>
          )}
        </div>
      </div>
      <p role="status" className={message?.ok ? 'text-ok' : 'text-danger'}>
        {message?.text}
      </p>
    </fieldset>
  );
}
