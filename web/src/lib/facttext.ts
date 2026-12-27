// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useTranslation } from 'react-i18next';
import { formatDateTime } from '@/lib/datetime';
import { decimal, gib } from '@/lib/format';
import type { ServerFacts } from '@/lib/status';

// useStatusText is the status of a server with since when it holds where
// known (SRV-009).
export function useStatusText({ status, since }: Pick<ServerFacts, 'status' | 'since'>): string {
  const { t, i18n } = useTranslation();
  const text = t(`status.${status}`);
  return since
    ? t('card.statusSince', { status: text, date: formatDateTime(since, i18n.language) })
    : text;
}

// useMemoryText is the RAM of a server, against its limit where it has one.
export function useMemoryText(): (used: number, limit?: number) => string {
  const { t, i18n } = useTranslation();
  const gb = (bytes: number) => decimal(i18n.language, gib(bytes));
  return (used, limit) =>
    limit
      ? t('card.memory', { used: gb(used), limit: gb(limit) })
      : t('card.gb', { value: gb(used) });
}
