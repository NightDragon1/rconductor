// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api, must } from '@/api/client';
import { Button } from '@/components/ui/button';
import { InviteAssignDialog } from './InviteAssign';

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
    <section
      aria-label={t('userZones.unassigned')}
      className="flex flex-col gap-2 rounded-lg border border-dashed border-control p-3"
    >
      <h2 className="text-sm font-semibold">{t('userZones.unassigned')}</h2>
      {items.map((u) => (
        <div key={u.id} className="flex flex-wrap items-center gap-3 text-sm">
          <span className="flex-1">
            <bdi className="font-mono">{u.pseudonym}</bdi>
            {u.deletion_at && (
              <span className="text-muted">
                {' · '}
                {t('userZones.deletedOn', {
                  date: new Date(u.deletion_at).toLocaleDateString(i18n.language, {
                    dateStyle: 'medium',
                  }),
                })}
              </span>
            )}
          </span>
          {!readOnly && (
            <Button
              variant="outline"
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
    </section>
  );
}
