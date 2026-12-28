// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { byZone } from '@/lib/zones';
import { isAdmin } from '@/lib/serverpage';
import { roleOf } from '@/nav';
import { useProfiles, type Server } from '@/api/servers';
import { useLiveServers } from '@/api/live-servers';
import { useSession } from '@/api/session';
import { useAreas, useZones } from '@/api/zones';
import { GroupFrame } from '@/components/GroupFrame';
import { PageHeader } from '@/components/PageHeader';
import { ServerCard } from '@/components/ServerCard';
import { Input } from '@/components/ui/input';
import { useNow } from '@/lib/format';
import { topProfile } from '@/lib/profiles';

function Cards({
  servers,
  profiles,
  now,
}: {
  servers: Server[];
  profiles: { id: string; name: string }[];
  now: number;
}) {
  const { t } = useTranslation();
  return (
    <div className="grid grid-cols-1 gap-stack md:grid-cols-2 2xl:grid-cols-3">
      {servers.map((s) => (
        <ServerCard
          key={s.id}
          server={s}
          profile={topProfile(t, s.profile_ids, profiles) || undefined}
          now={now}
        />
      ))}
    </div>
  );
}

// ServerBoard is a page of server cards with a search (F13), framed by zone
// for every role (UI-021). The tab bar below the title comes from the page
// (D-216).
export function ServerBoard({
  title,
  description,
  tabs,
}: {
  title: string;
  description: string;
  tabs?: ReactNode;
}) {
  const { t, i18n } = useTranslation();
  const { data: session } = useSession();
  // The names of the server admins only for admins (D-338); the backend
  // leaves them out for the other roles.
  const admin = !!session && isAdmin(roleOf(session));
  const zones = useZones();
  const areas = useAreas(admin);
  const servers = useLiveServers();
  const profiles = useProfiles();
  const now = useNow();
  const [query, setQuery] = useState('');

  const all = servers.data ?? [];
  const q = query.trim().toLowerCase();
  const shown = q ? all.filter((s) => s.name.toLowerCase().includes(q)) : all;
  const profileNames = profiles.data ?? [];

  let cards: ReactNode;
  if (servers.isPending || zones.isPending) {
    cards = <p className="text-body text-muted">{t('app.loading')}</p>;
  } else if (servers.isError) {
    cards = <p className="text-body text-danger">{t('app.error')}</p>;
  } else if (all.length === 0) {
    cards = <p className="text-body text-muted">{t('home.empty')}</p>;
  } else if (shown.length === 0) {
    cards = <p className="text-body text-muted">{t('home.noMatch')}</p>;
  } else if (!zones.data) {
    // Without the zones the cards still show, only without frames.
    cards = <Cards servers={shown} profiles={profileNames} now={now} />;
  } else {
    // Not collapsible, nothing remembered.
    cards = byZone(shown, zones.data, admin ? (areas.data ?? []) : [], i18n.language).map((g) => (
      <GroupFrame
        key={g.id}
        name={g.name ?? t('zones.unassigned')}
        summary={
          <>
            {t('home.hostSummary', { count: g.servers.length, ...g.counts })}
            {g.admins.length > 0 && (
              <>
                {' · '}
                <bdi>{g.admins.join(', ')}</bdi>
              </>
            )}
          </>
        }
      >
        <Cards servers={g.servers} profiles={profileNames} now={now} />
      </GroupFrame>
    ));
  }

  return (
    <div className="flex flex-col gap-section">
      <PageHeader title={title} description={description} tabs={tabs}>
        <p className="text-body text-muted">{t('home.summaryServers', { count: all.length })}</p>
      </PageHeader>
      <Input
        type="search"
        className="w-full sm:w-80"
        placeholder={t('home.search')}
        aria-label={t('home.searchLabel')}
        value={query}
        onChange={(e) => setQuery(e.target.value)}
      />
      {cards}
    </div>
  );
}
