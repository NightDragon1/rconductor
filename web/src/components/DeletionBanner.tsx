// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { useMe } from '@/api/me';
import { formatDateTime } from '@/lib/datetime';

// DeletionBanner warns an account without an active assignment that it
// will be deleted (ROLE-017, D-124); the panel sends the date in /me.
export function DeletionBanner() {
  const { t, i18n } = useTranslation();
  const me = useMe();
  const at = me.data?.deletion_at;
  if (!at) return null;
  const date = formatDateTime(at, i18n.language);
  return (
    <div
      role="alert"
      className="mb-4 rounded-lg border border-warn bg-surface-raised p-3 text-body"
    >
      {t('assignments.banner', { date })}{' '}
      <Link to="/profile/assignments" className="tap text-accent underline">
        {t('assignments.tab.assignments')}
      </Link>
    </div>
  );
}
