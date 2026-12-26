// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useTranslation } from 'react-i18next';
import { useSession } from '@/api/session';
import { useServerAdmins, useZoneAssignments } from '@/api/zones';
import { roleOf } from '@/nav';

// OwnedObjects names what ends with the users about to be deleted (D-106):
// their assignments and their server admin roles. Zones and lists of the
// areas stay. Only the RCON admin deletes (D-141); the backend decides.
export function OwnedObjects({ ids }: { ids: string[] }) {
  const { t } = useTranslation();
  const { data: session } = useSession();
  const admin = session ? roleOf(session) === 'rcon_admin' : false;
  const assignments = (useZoneAssignments(admin).data ?? []).filter((a) => ids.includes(a.user_id));
  const servers = (useServerAdmins(admin).data?.servers ?? []).filter((s) =>
    s.admin_ids.some((id) => ids.includes(id)),
  ).length;
  if (assignments.length === 0 && servers === 0) return null;
  return (
    <div className="grid gap-2 text-body">
      {assignments.length > 0 && (
        <div>
          <p className="text-muted">{t('admin.removeAssignments')}</p>
          <ul className="list-disc pl-5">
            {assignments.map((a) => (
              <li key={a.id}>
                <bdi>{a.zone_name}</bdi> ({t(`role.${a.role}`)})
              </li>
            ))}
          </ul>
        </div>
      )}
      {servers > 0 && <p>{t('admin.removeServerAdmin', { count: servers })}</p>}
      <p className="text-muted">{t('admin.removeKept')}</p>
    </div>
  );
}
