// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from '@tanstack/react-router';
import { useVirtualizer } from '@tanstack/react-virtual';
import {
  AlignLeft,
  EllipsisVertical,
  FileText,
  ListFilter,
  MessageSquare,
  Server,
  Terminal,
  Users,
  type LucideIcon,
} from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useServer } from '@/api/live-servers';
import {
  useAllowedCommands,
  useFavorites,
  usePlayersToPick,
  useProfiles,
  useRoleHere,
  useServers,
} from '@/api/servers';
import { useSession } from '@/api/session';
import { CommandPalette } from '@/components/CommandPalette';
import { ToolButton } from '@/components/ToolButton';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Input } from '@/components/ui/input';
import { marksOf, MAX_COMMANDS, ownCommands, visible, type Tracks } from '@/lib/console';
import { playerRule } from '@/lib/commandform';
import { isAdmin } from '@/lib/serverpage';
import { usePhone } from '@/lib/phone';
import { playersOf } from '@/lib/players';
import { cn } from '@/lib/utils';
import { CommandInput } from './CommandInput';
import { MemberConsole } from './CommandsTab';
import { CommandLine, ServerLines } from './ConsoleLines';
import { ConsoleMarks } from './ConsoleMarks';
import { MultiCommand } from './MultiCommand';
import { TemplatesPanel } from './TemplatesPanel';
import { useConsoleFeed } from './useConsoleFeed';
import { useFillHeight } from './useFillHeight';

// FavoritesBar switches between the favorite servers without a reload
// (CMD-001); each keeps its console in memory.
function FavoritesBar({ current }: { current: string }) {
  const { t } = useTranslation();
  const favorites = useFavorites();
  const servers = useServers();
  const list = (favorites.data ?? [])
    .map((id) => servers.data?.find((s) => s.id === id))
    .filter((s) => s !== undefined);
  if (list.length === 0) return null;
  return (
    <nav aria-label={t('console.favorites')} className="flex flex-wrap items-center gap-2">
      <span className="text-body text-muted">{t('console.favorites')}</span>
      {list.map((s) => (
        <Link
          key={s.id}
          to="/consoles/$serverId/console"
          params={{ serverId: s.id }}
          aria-current={s.id === current ? 'page' : undefined}
          className={cn(
            'tap rounded-md border px-2.5 py-1 font-mono text-body',
            s.id === current ? 'border-accent text-text' : 'border-control text-muted',
          )}
        >
          <bdi>{s.name}</bdi>
        </Link>
      ))}
    </nav>
  );
}

// ConsoleTab is the console of the role: the admin console, or for
// moderator and supporter the console of their own commands (CMD-003 rev
// 2, D-263); the backend decides on every command either way.
export function ConsoleTab() {
  const server = useServer();
  // The role on this server (ROLE-011): a server admin who moderates here
  // gets the console of his own commands.
  const role = useRoleHere(server?.id);
  if (!server || !role) return null;
  return isAdmin(role) ? <AdminConsole /> : <MemberConsole key={server.id} />;
}

// AdminConsole is the admin console (CMD-001, CMD-012 to CMD-015): a line
// per command, a timeline, tracks with a filter and the input with
// completion and the own commands on the arrow keys.
function AdminConsole() {
  const { t } = useTranslation();
  const { data: session } = useSession();
  const me = session?.user.id;
  const server = useServer();
  const id = server?.id ?? '';
  const hasAgent = !!server?.agent_id;
  // The messages of the game server come with some protocols only.
  const profiles = useProfiles();
  const hasMessages = !!server?.profile_ids?.some(
    (p) => profiles.data?.find((x) => x.id === p)?.server_messages,
  );
  // Styles only with a scheme from the profiles (CMD-017).
  const formatting = server?.formatting;
  const allowed = useAllowedCommands(id, !!id);
  const { players, stale, ask } = usePlayersToPick(id);
  // Running commands turn into failed ones without any event.
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const i = setInterval(() => setNow(Date.now()), 5000);
    return () => clearInterval(i);
  }, []);
  const [allTracks, setAllTracks] = useState<Record<string, Tracks>>({});
  const tracks = allTracks[id] ?? { own: true, others: true, logs: true, messages: true };
  const [filters, setFilters] = useState<Record<string, string>>({});
  const filter = filters[id] ?? '';
  const setFilter = (text: string) => setFilters((f) => ({ ...f, [id]: text }));
  // A draft belongs to its server: a switch must not carry it to another.
  const [drafts, setDrafts] = useState<Record<string, string>>({});
  const input = drafts[id] ?? '';
  const setInput = (text: string) => setDrafts((d) => ({ ...d, [id]: text }));
  const [walks, setWalks] = useState<Record<string, number>>({});
  const walk = walks[id] ?? -1;
  const setWalk = (i: number) => setWalks((w) => ({ ...w, [id]: i }));
  const [older, setOlder] = useState(false);
  const [templatesOpen, setTemplatesOpen] = useState(false);
  const [multiOpen, setMultiOpen] = useState(false);
  const phone = usePhone();
  const scroller = useRef<HTMLDivElement>(null);
  // Only the lines scroll; on a phone the page does too.
  const [filterOpen, setFilterOpen] = useState(false);
  const frame = useFillHeight<HTMLElement>(320);
  // Logs flow only while their track is shown (G2, UI-009).
  const { buf, send, loadOlder, history } = useConsoleFeed(
    id,
    hasAgent && tracks.logs,
    false,
    hasMessages,
  );

  const items = visible(
    buf,
    { ...tracks, logs: tracks.logs && hasAgent, messages: tracks.messages && hasMessages },
    filter,
    me,
  );
  // TanStack Virtual keeps its own state, so the React Compiler skips this
  // component; it renders as plain React (rule off in eslint.config.js).
  const rows = useVirtualizer({
    count: items.length,
    getScrollElement: () => scroller.current,
    estimateSize: (i) => {
      const b = items[i];
      return !b || b.kind === 'cmd' ? 16 : 16 * Math.max(b.lines.length, 1);
    },
    overscan: 20,
    initialRect: { width: 800, height: 600 },
    getItemKey: (i) => items[i]?.id ?? i,
  });
  // Follow new lines while the view is at the end, also those of an answer
  // to a command that stands there already, and when the view gets smaller
  // (suggestions, keyboard of a phone).
  const atEnd = useRef(true);
  const total = rows.getTotalSize();
  const height = rows.scrollRect?.height ?? 0;
  useEffect(() => {
    if (atEnd.current && items.length > 0) rows.scrollToIndex(items.length - 1, { align: 'end' });
  }, [items.length, total, height, rows]);

  const marks = marksOf(items, (i) => rows.measurementsCache[i]?.start ?? 0, total, height, now);

  const own = ownCommands(buf, me);
  const onSend = (command: string) => {
    atEnd.current = true;
    // The page above the console can be taller than the window (a phone
    // with a wrapped toolbar), so the end of the console would sit below
    // it; bring the console's end into the window, above the input (C427).
    scroller.current?.scrollIntoView({ block: 'nearest' });
    send.mutate(command);
  };
  if (!server) return null;
  const flip = (key: keyof Tracks) =>
    setAllTracks((a) => ({ ...a, [id]: { ...tracks, [key]: !tracks[key] } }));
  const track = (key: keyof Tracks, label: string, Icon: LucideIcon, color: string) => (
    <button
      type="button"
      aria-pressed={tracks[key]}
      onClick={() => flip(key)}
      className={cn(
        'flex min-h-11 items-center gap-1.5 rounded-md px-2.5 text-left text-body md:min-h-9',
        tracks[key] ? 'bg-surface-raised text-text ring-1 ring-border ring-inset' : 'text-muted',
      )}
    >
      <Icon aria-hidden size={15} className={cn('shrink-0', color)} />
      {label}
    </button>
  );
  const trackList = (
    <>
      {track('own', t('console.own'), Terminal, 'text-console-own')}
      {track('others', t('console.others'), Users, 'text-console-others')}
      {hasAgent && track('logs', t('console.logs'), AlignLeft, 'text-muted')}
      {hasMessages &&
        track('messages', t('console.messages'), MessageSquare, 'text-console-message')}
    </>
  );
  const palette = (
    <CommandPalette
      serverId={id}
      onUse={(command) => {
        setInput(command);
        setWalk(-1);
      }}
    />
  );
  const hidden = [
    !tracks.own,
    !tracks.others,
    hasAgent && !tracks.logs,
    hasMessages && !tracks.messages,
  ].filter(Boolean).length;
  const filterField = (
    <Input
      type="search"
      className="max-md:col-span-2 max-md:mt-1 md:ml-auto md:h-9 md:w-55 md:text-body"
      placeholder={t('console.filter')}
      aria-label={t('console.filterLabel')}
      value={filter}
      onChange={(e) => setFilter(e.target.value)}
    />
  );

  return (
    <div className="flex flex-col gap-stack">
      <FavoritesBar current={id} />
      <section
        ref={frame}
        aria-label={t('server.tab.console')}
        className="flex flex-col rounded-lg border border-border bg-surface"
      >
        {phone ? (
          // On a phone the lines get the room: tracks and filter open behind
          // a button that tells what is hidden, the tools behind a menu
          // (Design 11.1).
          <div className="border-b border-border">
            <div className="flex items-center gap-1 px-2 py-1">
              <Button
                variant="quiet"
                size="sm"
                className="gap-1.5"
                aria-expanded={filterOpen}
                onClick={() => setFilterOpen((o) => !o)}
              >
                <ListFilter aria-hidden size={16} />
                {hidden > 0
                  ? t('console.filterHidden', { count: hidden })
                  : t('console.filterButton')}
              </Button>
              <DropdownMenu modal={false}>
                <DropdownMenuTrigger asChild>
                  <Button
                    variant="quiet"
                    size="icon"
                    className="ml-auto"
                    aria-label={t('console.moreTools')}
                  >
                    <EllipsisVertical aria-hidden size={18} />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end">
                  <DropdownMenuItem onSelect={() => setTemplatesOpen(true)}>
                    {t('templates.title')}
                  </DropdownMenuItem>
                  <DropdownMenuItem onSelect={() => setMultiOpen(true)}>
                    {t('multi.open')}
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
            {filterOpen && (
              <div
                role="group"
                aria-label={t('console.tracks')}
                className="grid grid-cols-2 gap-1 px-3 pt-1 pb-3"
              >
                {trackList}
                {filterField}
              </div>
            )}
          </div>
        ) : (
          <div className="flex flex-wrap items-center gap-1 border-b border-border px-3 py-2">
            <div role="group" aria-label={t('console.tracks')} className="flex flex-wrap gap-1">
              {trackList}
            </div>
            {filterField}
          </div>
        )}
        <div className="relative flex min-h-0 flex-1">
          {/* The ground of the scroll bar, also where the system hides it. */}
          <div
            aria-hidden
            className="absolute inset-y-0 right-0 w-3 border-l border-border bg-surface-raised"
          />
          <div
            ref={scroller}
            className="relative flex-1 [scrollbar-color:var(--control-border)_transparent] [scrollbar-width:thin] overflow-y-auto pt-1.5 pb-2.5"
            onScroll={(e) => {
              const el = e.currentTarget;
              atEnd.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
            }}
          >
            {buf.cursor && buf.cmds.length < MAX_COMMANDS && (
              <Button
                variant="quiet"
                size="sm"
                className="mx-3 mb-2"
                disabled={older}
                onClick={() => {
                  setOlder(true);
                  atEnd.current = false;
                  void loadOlder()
                    .catch(() => undefined)
                    .finally(() => setOlder(false));
                }}
              >
                {t('console.older')}
              </Button>
            )}
            {buf.cursor && buf.cmds.length >= MAX_COMMANDS && (
              <p className="mx-3 mb-2 text-body text-muted">{t('console.olderInHistory')}</p>
            )}
            {history.isError && (
              <div role="alert" className="mx-3 mb-2 flex items-center gap-2 text-body text-danger">
                {t('console.historyFailed')}
                <Button variant="quiet" size="sm" onClick={() => void history.refetch()}>
                  {t('console.retry')}
                </Button>
              </div>
            )}
            {buf.loaded && items.length === 0 && (
              <p className="mx-3 text-body text-muted">{t('console.empty')}</p>
            )}
            <div className="relative w-full" style={{ height: total }}>
              {rows.getVirtualItems().map((v) => {
                const b = items[v.index];
                if (!b) return null;
                return (
                  <div
                    key={v.key}
                    data-index={v.index}
                    ref={rows.measureElement}
                    className="absolute top-0 left-0 w-full"
                    style={{ transform: `translateY(${v.start}px)` }}
                  >
                    {b.kind === 'cmd' ? (
                      <CommandLine b={b} own={b.userId === me} now={now} formatting={formatting} />
                    ) : (
                      <ServerLines b={b} />
                    )}
                  </div>
                );
              })}
            </div>
          </div>
          <ConsoleMarks
            marks={marks}
            onJump={(i) => {
              atEnd.current = false;
              rows.scrollToIndex(i, { align: 'start' });
            }}
          />
        </div>
        <CommandInput
          value={input}
          onChange={setInput}
          walk={walk}
          onWalk={setWalk}
          commands={allowed.data?.commands ?? []}
          players={playersOf(players.data)}
          stale={stale}
          onAskPlayer={ask}
          own={own}
          busy={send.isPending}
          onSend={onSend}
          offline={server.status !== 'connected'}
          user={me}
          palette={palette}
          tools={
            !phone && (
              <>
                <ToolButton
                  icon={FileText}
                  label={t('templates.title')}
                  onClick={() => setTemplatesOpen(true)}
                />
                <ToolButton
                  icon={Server}
                  label={t('multi.open')}
                  onClick={() => setMultiOpen(true)}
                />
              </>
            )
          }
        />
      </section>
      {multiOpen && <MultiCommand current={id} open onClose={() => setMultiOpen(false)} />}
      <TemplatesPanel
        serverId={id}
        isPlayer={playerRule(allowed.data?.player_pattern)}
        open={templatesOpen}
        onClose={() => setTemplatesOpen(false)}
        onUse={(command) => {
          setInput(command);
          setWalk(-1);
        }}
      />
    </div>
  );
}
