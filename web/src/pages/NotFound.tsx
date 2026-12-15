// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { PageHeader } from '@/components/PageHeader';

export function NotFoundPage() {
  const { t } = useTranslation();
  return (
    <main className="flex flex-col gap-stack p-8">
      <PageHeader title={t('notFound.title')} description="" />
      <Link to="/" className="tap text-accent underline">
        {t('notFound.back')}
      </Link>
    </main>
  );
}
