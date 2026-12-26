// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { Navigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { useSession } from '@/api/session';
import { ServerBoard } from '@/components/ServerBoard';
import { TabBar } from '@/components/TabBar';
import { usePhone } from '@/lib/phone';
import { navContext, roleOf, serverViews, shown } from '@/nav';
import { ServersAdminPage } from '@/pages/admin/ServersAdmin';
import { TopologyPage } from '@/pages/Topology';

// ServerTabs are the tabs of the main entry Consoles (Design 6.2, D-222,
// FB-18),
// below the title of each tab's page: a tab the role may not open is
// hidden; the route and the backend check anyway. One tab alone needs no
// bar. A phone has no topology, only the cards (FB-26).
export function ServerTabs() {
  const { t } = useTranslation();
  const { data: session } = useSession();
  const phone = usePhone();
  const tabs = session
    ? serverViews.filter(
        (e) =>
          shown(e, roleOf(session), navContext(session.ui)) && !(phone && e.key === 'topology'),
      )
    : [];
  if (tabs.length < 2) return null;
  return (
    <TabBar
      label={t('servers.tabs')}
      tabs={tabs.map((e) => ({ to: e.to, label: t(`servers.tab.${e.key}`) }))}
    />
  );
}

// ServersPage lists the servers in scope as cards with a search (F13),
// framed by host for every role (UI-021) since the overview shows no
// cards any more (D-222).
export function ServersPage() {
  const { t } = useTranslation();
  return (
    <ServerBoard
      title={t('nav.consoles')}
      description={t('servers.explainCards')}
      hosts
      tabs={<ServerTabs />}
    />
  );
}

// ServersManagePage is the management of servers under Administration
// (FB-18); the server admin reads it only, as before.
export function ServersManagePage() {
  return <ServersAdminPage />;
}

// ServersTopologyPage is the topology as a tab of Consoles (D-222); a
// phone gets the cards instead (FB-26).
export function ServersTopologyPage() {
  const phone = usePhone();
  if (phone) return <Navigate to="/consoles" replace />;
  return <TopologyPage tabs={<ServerTabs />} />;
}
