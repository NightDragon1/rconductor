// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { QueryClient } from '@tanstack/react-query';
import {
  createRootRouteWithContext,
  createRoute,
  createRouter,
  Outlet,
  notFound,
  redirect,
} from '@tanstack/react-router';
import { fetchSession, sessionKey } from '@/api/session';
import { entryFor, navContext, roleOf, shown } from '@/nav';
import { placeholder } from '@/pages/Placeholder';
import { ChangePasswordPage } from '@/pages/ChangePassword';
import { ConfirmEmailPage } from '@/pages/ConfirmEmail';
import { HomePage } from '@/pages/Home';
import { allowedCommandsQuery, roleHere, serversQuery } from '@/api/servers';
import { defaultTab, tabsFor, type Tab } from '@/lib/serverpage';
import { ConsoleTab } from '@/pages/server/ConsoleTab';
import { HistoryTab } from '@/pages/server/HistoryTab';
import { LogsTab } from '@/pages/server/LogsTab';
import { OverviewTab } from '@/pages/server/OverviewTab';
import { ServerLayout } from '@/pages/server/ServerLayout';
import { ServersManagePage, ServersPage, ServersTopologyPage } from '@/pages/Servers';
import { AgentsPage } from '@/pages/admin/Agents';
import { BackupsPage } from '@/pages/admin/Backups';
import { DesktopOnly } from '@/pages/DesktopOnly';
import { SettingsPage } from '@/pages/admin/Settings';
import { SystemLogPage } from '@/pages/admin/SystemLog';
import { AuditPage } from '@/pages/Audit';
import { ProfilesPage } from '@/pages/Profiles';
import { MessagesPage } from '@/pages/Messages';
import { RecoverPage } from '@/pages/Recover';
import { SetupSecondFactorPage } from '@/pages/SetupSecondFactor';
import { ProfilePage } from '@/pages/Profile';
import { ProfileAssignmentsPage } from '@/pages/ProfileAssignments';
import { CommandListsPage } from '@/pages/admin/CommandLists';
import { UsersPage } from '@/pages/admin/Users';
import { ZonesPage } from '@/pages/admin/Zones';
import { InvitePage } from '@/pages/Invite';
import { LoginPage } from '@/pages/Login';
import { NotFoundPage } from '@/pages/NotFound';
import { Shell } from '@/pages/Shell';

export interface RouterContext {
  queryClient: QueryClient;
}

const rootRoute = createRootRouteWithContext<RouterContext>()({
  component: Outlet,
  notFoundComponent: NotFoundPage,
});

// The invitation is open without a session; the token comes in the
// fragment (revision 2.4 candidate 23).
const inviteRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: 'invite',
  component: InvitePage,
});

const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: 'login',
  component: LoginPage,
});

// Everything else needs a session; a forced password change allows only
// the change itself (AUTH-010).
const sessionRoute = (ctx: RouterContext) =>
  ctx.queryClient.fetchQuery({ queryKey: sessionKey, queryFn: fetchSession, staleTime: 60_000 });

const changePasswordRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: 'change-password',
  beforeLoad: async ({ context }) => {
    if (!(await sessionRoute(context))) throw redirect({ to: '/login' });
  },
  component: ChangePasswordPage,
});

// While the RCON admin requires the second factor and the user has none,
// only its setup is open (AUTH-008).
const setupSecondFactorRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: 'setup-second-factor',
  beforeLoad: async ({ context }) => {
    if (!(await sessionRoute(context))) throw redirect({ to: '/login' });
  },
  component: SetupSecondFactorPage,
});

// The recovery of the second factor needs no session (AUTH-008).
const recoverRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: 'recover',
  component: RecoverPage,
});

// The link of a new mail address needs no session (D-211).
const confirmEmailRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: 'confirm-email',
  component: ConfirmEmailPage,
});

const appRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: 'app',
  beforeLoad: async ({ context }) => {
    const s = await sessionRoute(context);
    if (!s) throw redirect({ to: '/login' });
    if (s.must_change_password) throw redirect({ to: '/change-password' });
    if (s.totp_setup_required) throw redirect({ to: '/setup-second-factor' });
  },
  component: Shell,
});

const homeRoute = createRoute({ getParentRoute: () => appRoute, path: '/', component: HomePage });

// A page outside the role's navigation does not exist for it (Design 6.2).
// The guard needs only the session: no other request goes out for a page
// the role may not see. The backend checks every request anyway.
function guarded(path: string, key: string, component?: () => React.JSX.Element | null) {
  const Page = component ?? placeholder(key);
  return createRoute({
    getParentRoute: () => appRoute,
    path,
    beforeLoad: async ({ context }) => {
      const entry = entryFor(path);
      const s = await sessionRoute(context);
      if (!entry || !s) throw notFound();
      if (!shown(entry, roleOf(s), navContext(s.ui))) throw notFound();
    },
    component: entryFor(path)?.desktop
      ? () => (
          <DesktopOnly page={key}>
            <Page />
          </DesktopOnly>
        )
      : Page,
  });
}

const pages = [
  guarded('/audit', 'audit', AuditPage),
  guarded('/profiles', 'profiles', ProfilesPage),
  guarded('/messages', 'messages', MessagesPage),
  guarded('/admin/users', 'users', UsersPage),
  // Manage servers sits under Administration, above Zones (FB-18, D-262).
  guarded('/admin/servers', 'serverAdmin', ServersManagePage),
  guarded('/admin/zones', 'zones', ZonesPage),
  guarded('/admin/command-lists', 'commandLists', CommandListsPage),
  guarded('/admin/agents', 'agents', AgentsPage),
  guarded('/admin/settings', 'settings', SettingsPage),
  guarded('/admin/backups', 'backups', BackupsPage),
  guarded('/admin/system-log', 'systemLog', SystemLogPage),
  // Topology is the second tab of Consoles; the static segment ranks
  // before consoles/$serverId, and server IDs are UUIDs.
  guarded('/consoles/topology', 'topology', ServersTopologyPage),
];

// Servers became Consoles (FB-18, D-262): every former address leads to
// its new place, and the guard there decides for the role. /topology was
// a menu entry before 1.4 (D-222); /servers/manage moved to
// Administration.
const oldAddress: string = '/consoles';
function moved(splat: string): string {
  if (splat === 'manage') return '/admin/servers';
  return splat === '' ? oldAddress : `${oldAddress}/${splat}`;
}
const oldServersRoute = createRoute({
  getParentRoute: () => appRoute,
  path: 'servers',
  beforeLoad: () => {
    throw redirect({ to: moved(''), replace: true });
  },
});
const oldServersSplatRoute = createRoute({
  getParentRoute: () => appRoute,
  path: 'servers/$',
  beforeLoad: ({ params }) => {
    const splat = (params as { _splat?: string })._splat ?? '';
    throw redirect({ to: moved(splat.replace(/\/$/, '')), replace: true });
  },
});
const oldTopologyRoute = createRoute({
  getParentRoute: () => appRoute,
  path: 'topology',
  beforeLoad: () => {
    throw redirect({ to: moved('topology'), replace: true });
  },
});
const consolesRoute = createRoute({
  getParentRoute: () => appRoute,
  path: 'consoles',
  component: ServersPage,
});

// The server page (Design 6.3, 6.4): the loader reads the server from the
// list in scope; a server outside it does not exist (Design 3.1).
const serverRoute = createRoute({
  getParentRoute: () => appRoute,
  path: 'consoles/$serverId',
  loader: async ({ context, params }) => {
    const list = await context.queryClient.ensureQueryData(serversQuery);
    if (!list.some((s) => s.id === params.serverId)) throw notFound();
  },
  component: ServerLayout,
});

// roleOnServer is the role on one server (ROLE-011): a server admin is
// admin only where the backend gives him free input.
async function roleOnServer(context: { queryClient: QueryClient }, serverId: string) {
  const s = await sessionRoute(context);
  const role = s ? roleOf(s) : undefined;
  if (role !== 'server_admin') return role;
  // A server outside the scope does not exist (Design 3.1); it is not asked.
  const list = await context.queryClient.ensureQueryData(serversQuery);
  if (!list.some((x) => x.id === serverId)) throw notFound();
  const allowed = await context.queryClient.ensureQueryData(allowedCommandsQuery(serverId));
  return roleHere(role, allowed.free_input);
}

const serverIndexRoute = createRoute({
  getParentRoute: () => serverRoute,
  path: '/',
  beforeLoad: async ({ context, params }) => {
    const role = await roleOnServer(context, params.serverId);
    throw redirect({
      to: `/consoles/$serverId/${defaultTab(role)}`,
      params: { serverId: params.serverId },
      replace: true,
    });
  },
});

// A tab the role may not see does not exist for it (Design 6.3): the
// guard needs only the session, so no other request goes out. Logs need
// an agent; without one the tab does not exist either (F11).
function serverTab(tab: Tab, component: () => React.JSX.Element | null) {
  return createRoute({
    getParentRoute: () => serverRoute,
    path: tab,
    beforeLoad: async ({ context, params }) => {
      const role = await roleOnServer(context, params.serverId);
      if (!tabsFor(role, true).includes(tab)) throw notFound();
      if (tab === 'logs') {
        const list = await context.queryClient.ensureQueryData(serversQuery);
        if (!list.find((x) => x.id === params.serverId)?.agent_id) throw notFound();
      }
    },
    component,
  });
}
// The tab Commands of moderator and supporter became their console
// (FB-19, D-272); its former address leads there.
const oldCommandsRoute = createRoute({
  getParentRoute: () => serverRoute,
  path: 'commands',
  beforeLoad: ({ params }) => {
    throw redirect({
      to: '/consoles/$serverId/console',
      params: { serverId: params.serverId },
      replace: true,
    });
  },
});
const serverTabs = [
  serverTab('overview', OverviewTab),
  serverTab('console', ConsoleTab),
  serverTab('logs', LogsTab),
  serverTab('history', HistoryTab),
];
const profileRoute = createRoute({
  getParentRoute: () => appRoute,
  path: 'profile',
  component: ProfilePage,
});

// The own assignments (UI-027, D-126).
const profileAssignmentsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: 'profile/assignments',
  component: ProfileAssignmentsPage,
});

const routeTree = rootRoute.addChildren([
  loginRoute,
  inviteRoute,
  changePasswordRoute,
  setupSecondFactorRoute,
  recoverRoute,
  confirmEmailRoute,
  appRoute.addChildren([
    homeRoute,
    consolesRoute,
    serverRoute.addChildren([serverIndexRoute, ...serverTabs, oldCommandsRoute]),
    profileRoute,
    profileAssignmentsRoute,
    oldServersRoute,
    oldServersSplatRoute,
    oldTopologyRoute,
    ...pages,
  ]),
]);

// The base path comes from <base href> (RCD_BASE_PATH, issue #88).
export function basepath(): string {
  const p = new URL(document.baseURI).pathname.replace(/\/$/, '');
  return p === '' ? '/' : p;
}

export function makeRouter(queryClient: QueryClient) {
  return createRouter({ routeTree, basepath: basepath(), context: { queryClient } });
}

declare module '@tanstack/react-router' {
  interface Register {
    router: ReturnType<typeof makeRouter>;
  }
}
