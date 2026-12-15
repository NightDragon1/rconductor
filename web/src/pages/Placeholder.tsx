// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useTranslation } from 'react-i18next';
import { PageHeader } from '@/components/PageHeader';

// placeholder stands in for a page that a later step of M4 builds.
export function placeholder(key: string) {
  return function PlaceholderPage() {
    const { t } = useTranslation();
    return <PageHeader title={t(`nav.${key}`)} description={t('app.later')} />;
  };
}
