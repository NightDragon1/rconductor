// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import {
  BookOpen,
  Boxes,
  Bot,
  DatabaseBackup,
  FileClock,
  LayoutGrid,
  ListChecks,
  Mail,
  Network,
  ScrollText,
  Server,
  Settings,
  UsersRound,
  type LucideIcon,
} from 'lucide-react';
import type { components } from '@/api/schema';

export type Role = components['schemas']['Role'];

// NavContext holds what decides beyond the role: a moderator manages
// supporters only with the global switch and his own release (Design 6.2,
// ROLE-006).
export interface NavContext {
  supportersEnabled: boolean;
  supportersAllowed: boolean;
}

type Session = components['schemas']['Session'];

// roleOf is the role the interface shows and hides by (ROLE-011, UI-026):
// the account role of the RCON admin; for a member the highest role the
// session tells, server admin somewhere, else moderator while he manages
// supporters, else member (moderator or supporter on the servers he
// sees). It only hides; the backend decides per server.
export function roleOf(s: Pick<Session, 'user' | 'ui'>): Role {
  if (s.user.role !== 'member') return s.user.role;
  if (s.ui.server_admin) return 'server_admin';
  if (s.ui.supporters_enabled && s.ui.supporters_allowed) return 'moderator';
  return 'member';
}

export interface NavEntry {
  to: string;
  key: string; // i18n key below nav.
  icon: LucideIcon;
  // allowed decides per role (Design 6.2); entries without right are
  // hidden, not greyed. The backend checks every request anyway.
  allowed: (role: Role, me: NavContext) => boolean;
  // desktop marks a page to set the panel up: a phone does not show it
  // (UI-012). That is no right; the backend decides.
  desktop?: boolean;
}

// navContext takes what the entries need from the session.
export function navContext(ui: Session['ui']): NavContext {
  return {
    supportersEnabled: ui.supporters_enabled,
    supportersAllowed: ui.supporters_allowed,
  };
}

// shown decides by the entry's rule.
export function shown(e: NavEntry, role: Role, me: NavContext): boolean {
  return e.allowed(role, me);
}

const admins = (r: Role) => r === 'rcon_admin' || r === 'server_admin';
const rconAdmin = (r: Role) => r === 'rcon_admin';

export const mainNav: NavEntry[] = [
  { to: '/', key: 'overview', icon: LayoutGrid, allowed: () => true },
  { to: '/consoles', key: 'consoles', icon: Server, allowed: () => true },
  { to: '/audit', key: 'audit', icon: FileClock, allowed: admins },
  // Read only for every role (UI-020); the backend shows each role what it may see.
  { to: '/profiles', key: 'profiles', icon: BookOpen, allowed: () => true, desktop: true },
  // Every role receives messages (MSG-001 to MSG-003); the backend shows
  // each role its own.
  { to: '/messages', key: 'messages', icon: Mail, allowed: () => true },
];

export const adminNav: NavEntry[] = [
  {
    to: '/admin/users',
    key: 'users',
    icon: UsersRound,
    allowed: (r, me) =>
      admins(r) || (r === 'moderator' && me.supportersEnabled && me.supportersAllowed),
  },
  // Manage servers moved here from Servers, above Zones (FB-18, D-262).
  { to: '/admin/servers', key: 'manageServers', icon: Server, allowed: admins, desktop: true },
  // Zones replace the groups of the old model (UI-026, UI-028).
  { to: '/admin/zones', key: 'zones', icon: Boxes, allowed: admins },
  {
    to: '/admin/command-lists',
    key: 'commandLists',
    icon: ListChecks,
    allowed: admins,
    desktop: true,
  },
  { to: '/admin/agents', key: 'agents', icon: Bot, allowed: rconAdmin, desktop: true },
  { to: '/admin/settings', key: 'settings', icon: Settings, allowed: rconAdmin, desktop: true },
  // Backups of the database (NFR-022, D-392).
  { to: '/admin/backups', key: 'backups', icon: DatabaseBackup, allowed: rconAdmin, desktop: true },
  // System log of the panel and of the agents (UI-025, D-091).
  { to: '/admin/system-log', key: 'systemLog', icon: ScrollText, allowed: rconAdmin },
];

// The tabs of the main entry Consoles (FB-18): the cards for every role,
// the topology for the admins (Design 6.2). The keys sit below servers.tab.
export const serverViews: NavEntry[] = [
  { to: '/consoles', key: 'cards', icon: LayoutGrid, allowed: () => true },
  // Topology is a tab since 1.4 (D-222).
  { to: '/consoles/topology', key: 'topology', icon: Network, allowed: admins },
];

// desktopNote is the key of the text below the menu of a phone: which pages
// of the role are on the desktop only.
export function desktopNote(role: Role): string {
  if (role === 'rcon_admin') return 'nav.desktopOnly.all';
  return role === 'server_admin' ? 'nav.desktopOnly.servers' : 'nav.desktopOnly.profiles';
}

export function entryFor(path: string): NavEntry | undefined {
  return [...mainNav, ...adminNav, ...serverViews].find((e) => e.to === path);
}
