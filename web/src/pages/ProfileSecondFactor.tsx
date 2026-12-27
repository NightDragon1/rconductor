// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api, ApiError, must } from '@/api/client';
import { meKey } from '@/api/me';
import { PasswordConfirmDialog } from '@/components/PasswordConfirmDialog';
import { confirmProblem } from '@/lib/confirmProblem';
import { TwoFactorSetup, type Setup } from '@/components/TwoFactorSetup';
import { Section } from '@/components/layout/Section';
import { Button } from '@/components/ui/button';
import { useText, type Say } from '@/lib/message';

const key = ['me', 'second-factor'] as const;

// ProfileSecondFactor is the own second factor (AUTH-008). Switching it on
// or off asks for the password, and to switch off for a code, in the
// dialog of the profile (D-213): a session alone must not lock its owner
// out. The address for the recovery is the one of the account details.
export function ProfileSecondFactor() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const sf = useQuery({
    queryKey: key,
    queryFn: async () => must(await api.GET('/me/second-factor')),
  });
  const [asking, setAsking] = useState<'on' | 'off' | null>(null);
  const [setup, setSetup] = useState<Setup | null>(null);
  const [done, setDone] = useText();
  if (!sf.data) return null;
  const on = sf.data.enabled;

  const refused = (e: unknown): Say =>
    confirmProblem(e) ??
    ((t) =>
      t(
        e instanceof ApiError && e.problem?.reason === 'conflict'
          ? 'twofactor.requiredOn'
          : 'admin.reason.other',
      ));

  const apply = async (password: string, code: string): Promise<Say | null> => {
    try {
      if (asking === 'on') {
        setSetup(must(await api.POST('/me/second-factor/setup', { body: { password } })));
      } else {
        must(await api.POST('/me/second-factor/disable', { body: { password, code } }));
        setDone((t) => t('twofactor.off'));
        await qc.invalidateQueries({ queryKey: key });
        await qc.invalidateQueries({ queryKey: meKey });
      }
      setAsking(null);
      return null;
    } catch (e) {
      return refused(e);
    }
  };

  return (
    <Section title={t('twofactor.title')}>
      <p className="text-body">{t(on ? 'twofactor.isOn' : 'twofactor.isOff')}</p>
      {done && (
        <p role="status" className="text-body text-ok">
          {done}
        </p>
      )}
      {!on && !setup && (
        <Button className="self-start" onClick={() => setAsking('on')}>
          {t('twofactor.start')}
        </Button>
      )}
      {!on && setup && (
        <TwoFactorSetup
          initial={setup}
          onDone={() => {
            setSetup(null);
            setDone((t) => t('twofactor.nowOn'));
            void qc.invalidateQueries({ queryKey: key });
            void qc.invalidateQueries({ queryKey: meKey });
          }}
        />
      )}
      {on && sf.data.required && (
        <p className="text-body text-muted">{t('twofactor.requiredOn')}</p>
      )}
      {on && !sf.data.required && (
        <Button
          variant="secondary"
          className="self-start border-danger text-danger"
          onClick={() => setAsking('off')}
        >
          {t('twofactor.switchOff')}
        </Button>
      )}
      <PasswordConfirmDialog
        open={asking !== null}
        items={[t(asking === 'off' ? 'twofactor.itemOff' : 'twofactor.itemOn')]}
        code={asking === 'off'}
        onApply={apply}
        onClose={() => setAsking(null)}
      />
    </Section>
  );
}
