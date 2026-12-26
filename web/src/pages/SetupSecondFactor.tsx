// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQueryClient } from '@tanstack/react-query';
import { useNavigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { api } from '@/api/client';
import { sessionKey } from '@/api/session';
import { TwoFactorSetup } from '@/components/TwoFactorSetup';
import { Button } from '@/components/ui/button';
import { AuthFrame } from '@/components/AuthFrame';

// SetupSecondFactorPage is the only page while the RCON admin requires the
// second factor and the user has none (AUTH-008); the backend refuses
// everything else anyway.
export function SetupSecondFactorPage() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const done = async () => {
    await qc.invalidateQueries({ queryKey: sessionKey });
    await navigate({ to: '/' });
  };
  const logout = async () => {
    await api.POST('/auth/logout');
    qc.setQueryData(sessionKey, null);
    await navigate({ to: '/login' });
  };
  return (
    <AuthFrame
      title={t('twofactor.requiredTitle')}
      description={t('twofactor.requiredExplain')}
      wide
    >
      <TwoFactorSetup onDone={() => void done()} />
      <Button variant="quiet" className="self-start" onClick={() => void logout()}>
        {t('nav.logout')}
      </Button>
    </AuthFrame>
  );
}
