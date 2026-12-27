// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { FormError } from '@/components/AuthFrame';
import { Field } from '@/components/layout/Field';
import { RequiredLegend } from '@/components/layout/RequiredLegend';
import { PasswordInput } from '@/components/PasswordInput';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { useText, type Say } from '@/lib/message';

// PasswordConfirmDialog asks for the password, and with the second factor
// on for a code, before changes that need it apply (D-213). apply returns
// the text of a refusal, or null when done; the dialog stays open on a
// refusal.
export function PasswordConfirmDialog({
  open,
  items,
  others = false,
  code,
  onApply,
  onClose,
}: {
  open: boolean;
  items: string[];
  others?: boolean;
  code: boolean;
  onApply: (password: string, code: string) => Promise<Say | null>;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [error, setError] = useText();
  const [busy, setBusy] = useState(false);

  const submit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const f = new FormData(e.currentTarget);
    setBusy(true);
    setError();
    const refused = await onApply(String(f.get('password')), String(f.get('code') ?? ''));
    setBusy(false);
    if (refused) setError(refused);
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        if (!o) {
          setError();
          onClose();
        }
      }}
    >
      <DialogContent>
        <DialogTitle>{t('passwordConfirm.title')}</DialogTitle>
        <DialogDescription>{t('passwordConfirm.explain')}</DialogDescription>
        <ul className="list-disc pl-5 text-body">
          {items.map((i) => (
            <li key={i}>{i}</li>
          ))}
        </ul>
        {others && <p className="text-body text-muted">{t('passwordConfirm.others')}</p>}
        <form className="flex flex-col gap-stack" onSubmit={(e) => void submit(e)}>
          <Field label={t('passwordConfirm.password')} required>
            {(c) => (
              <PasswordInput {...c} name="password" autoComplete="current-password" required />
            )}
          </Field>
          {code && (
            <Field label={t('passwordConfirm.code')} required>
              {(c) => (
                <Input
                  {...c}
                  name="code"
                  inputMode="numeric"
                  autoComplete="one-time-code"
                  maxLength={16}
                  required
                />
              )}
            </Field>
          )}
          <RequiredLegend />
          <FormError text={error} />
          <div className="flex justify-end gap-2">
            <DialogClose asChild>
              <Button type="button" variant="quiet">
                {t('passwordConfirm.cancel')}
              </Button>
            </DialogClose>
            <Button type="submit" disabled={busy}>
              {t('passwordConfirm.apply')}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}
