// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api, must } from '@/api/client';
import { Section } from '@/components/layout/Section';
import { Button } from '@/components/ui/button';
import { InviteAssignDialog } from './InviteAssign';
import { formatDateTime } from '@/lib/datetime';

export const unassignedKey = ['users', 'unassigned'] as const;

// UnassignedUsers lists the accounts without assignment whose last one
// was in the caller's areas (D-125), with the day of their deletion
// (ROLE-017) and Assign. Whom the list holds decides the backend; a
// caller without the right gets nothing and the list stays hidden.
export function UnassignedUsers({
  rconAdmin,
  readOnly,
}: {
  rconAdmin: boolean;
  readOnly: boolean;
}) {
  const { t, i18n } = useTranslation();
  const q = useQuery({
    queryKey: unassignedKey,
    queryFn: async () => {
      const r = await api.GET('/users/unassigned');
      return r.response.ok ? must(r).items : [];
    },
  });
  const [assign, setAssign] = useState<{ id: string; key: number } | null>(null);
  const items = q.data ?? [];
  if (items.length === 0) return null;
  return (
    <Section title={t('userZones.unassigned')}>
      {items.map((u) => (
        <div key={u.id} className="flex flex-wrap items-center gap-3 text-body">
          <span className="flex-1">
            <bdi className="font-mono">{u.pseudonym}</bdi>
            {u.deletion_at && (
              <span className="text-muted">
                {' · '}
                {t('userZones.deletedOn', {
                  date: formatDateTime(u.deletion_at, i18n.language),
                })}
              </span>
            )}
          </span>
          {!readOnly && (
            <Button
              variant="secondary"
              size="sm"
              onClick={() => setAssign({ id: u.id, key: Date.now() })}
            >
              {t('invite14.assign')}
            </Button>
          )}
        </div>
      ))}
      {assign && (
        <InviteAssignDialog
          key={assign.key}
          open
          rconAdmin={rconAdmin}
          userID={assign.id}
          onClose={() => setAssign(null)}
        />
      )}
    </Section>
  );
}
