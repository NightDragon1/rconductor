// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from '@tanstack/react-router';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { PageHeader } from '@/components/PageHeader';
import { Button } from '@/components/ui/button';
import { usePhone } from '@/lib/phone';

// DesktopOnly shows a hint on a phone instead of a page that is made for
// the desktop (UI-012); page is its key below nav. It only
// decides what is shown: the backend checks every request the same.
export function DesktopOnly({ page, children }: { page: string; children: ReactNode }) {
  const { t } = useTranslation();
  if (!usePhone()) return children;
  return (
    <div className="flex flex-col gap-section">
      <PageHeader title={t(`nav.${page}`)} description={null} />
      <div className="flex flex-col items-start gap-3">
        <h2 className="text-section-title font-semibold">{t('desktopOnly.title')}</h2>
        <p className="text-body text-muted">{t('desktopOnly.text')}</p>
        <Button asChild>
          <Link to="/">{t('desktopOnly.back')}</Link>
        </Button>
      </div>
    </div>
  );
}
