// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useServers } from '@/api/servers';
import { useSession } from '@/api/session';
import { useManagedUsers } from '@/api/users';
import { useAreas, useServerAdmins, useZoneAssignments, useZones } from '@/api/zones';
import { Field } from '@/components/layout/Field';
import { PageHeader } from '@/components/PageHeader';
import { usePhone } from '@/lib/phone';
import { tabLook } from '@/components/tabLook';
import { cn } from '@/lib/utils';
import { Button } from '@/components/ui/button';
import { InviteAssignDialog } from './InviteAssign';
import { AdminColumns } from './ZonesAdmins';
import { ownAreaLabel } from '@/lib/area';
import { AreaZones } from './ZonesArea';

// ZonesPage is the structure of the rights model 1.4 (UI-026, D-127): the
// RCON admin assigns server admins in columns, and every admin arranges
// the zones of his areas. People are edited under Users only.
export function ZonesPage() {
  const { t } = useTranslation();
  const { data: session } = useSession();
  const phone = usePhone();
  const rcon = session?.user.role === 'rcon_admin';
  const [tab, setTab] = useState<'admins' | 'areas'>(rcon ? 'admins' : 'areas');
  const [area, setArea] = useState<string | null>(null);
  const [invite, setInvite] = useState<{ zone?: string; key: number } | null>(null);
  const servers = useServers();
  const users = useManagedUsers();
  const admins = useServerAdmins(rcon);
  const areas = useAreas();
  const zones = useZones();
  const assignments = useZoneAssignments();

  const zoneName = (id: string) => zones.data?.find((z) => z.id === id)?.name ?? id;
  const list = areas.data ?? [];
  const current = list.find((a) => a.key === area) ?? list[0];

  return (
    <div className="flex flex-col gap-4">
      <PageHeader
        title={t('zones.title')}
        description={t('zones.description')}
        actions={
          <Button onClick={() => setInvite({ key: Date.now() })}>{t('zones.invite')}</Button>
        }
      />
      <div role="tablist" aria-label={t('zones.title')} {...tabRow(phone)}>
        {rcon && (
          <TabButton active={tab === 'admins'} onClick={() => setTab('admins')}>
            {t('zones.tabAdmins')}
          </TabButton>
        )}
        <TabButton active={tab === 'areas'} onClick={() => setTab('areas')}>
          {t('zones.tabAreas')}
        </TabButton>
      </div>
      {tab === 'admins' && rcon && admins.data && (
        <AdminColumns
          admins={admins.data}
          servers={servers.data ?? []}
          users={users.data ?? []}
          zoneName={zoneName}
        />
      )}
      {tab === 'areas' && (
        <>
          {list.length > 1 && phone && (
            <Field label={t('zones.area')}>
              {(c) => (
                <select
                  {...c}
                  className="h-11 w-full rounded-md border border-control bg-surface px-3 text-body text-text"
                  value={current?.key}
                  onChange={(e) => setArea(e.target.value)}
                >
                  {list.map((a) => (
                    <option key={a.key} value={a.key}>
                      {ownAreaLabel(t, a, zones.data ?? [])} · {a.server_ids.length}
                    </option>
                  ))}
                </select>
              )}
            </Field>
          )}
          {list.length > 1 && !phone && (
            <div role="tablist" aria-label={t('zones.area')} className="flex flex-wrap gap-1">
              {list.map((a) => (
                <TabButton
                  key={a.key}
                  active={a.key === current?.key}
                  onClick={() => setArea(a.key)}
                >
                  {ownAreaLabel(t, a, zones.data ?? [])} · {a.server_ids.length}
                </TabButton>
              ))}
            </div>
          )}
          {current ? (
            <AreaZones
              area={current}
              zones={zones.data ?? []}
              servers={servers.data ?? []}
              assignments={assignments.data ?? []}
              users={users.data ?? []}
              onInvite={(zone) => setInvite({ zone, key: Date.now() })}
            />
          ) : (
            <p className="text-body text-muted">{t('zones.noAreas')}</p>
          )}
        </>
      )}
      {invite && (
        <InviteAssignDialog
          key={invite.key}
          open
          rconAdmin={rcon}
          zoneID={invite.zone}
          onClose={() => setInvite(null)}
        />
      )}
    </div>
  );
}

// tabRow is the row of the views; on a phone it is the tab bar (FB-14,
// FB-26) and scrolls sideways like it.
const tabRow = (phone: boolean) =>
  phone ? { className: tabLook.bar, 'data-scrolls': '' } : { className: 'flex flex-wrap gap-1' };

function TabButton({
  active,
  onClick,
  children,
}: {
  active: boolean;
  onClick: () => void;
  children: React.ReactNode;
}) {
  const phone = usePhone();
  return (
    <button
      type="button"
      role="tab"
      aria-selected={active}
      onClick={onClick}
      className={
        phone
          ? cn('min-h-11 text-body', tabLook.tab, active && tabLook.open)
          : `min-h-11 rounded-md border px-3 text-body ${
              active ? 'border-accent bg-surface-raised font-semibold' : 'border-border text-muted'
            }`
      }
    >
      {children}
    </button>
  );
}
