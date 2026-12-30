// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from '@tanstack/react-router';
import { useVirtualizer } from '@tanstack/react-virtual';
import {
  AlignLeft,
  FileText,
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
  usePlayers,
  useProfiles,
  useRoleHere,
  useServers,
} from '@/api/servers';
import { useSession } from '@/api/session';
import { CommandPalette } from '@/components/CommandPalette';
import { ToolButton } from '@/components/ToolButton';
import { Button } from '@/components/ui/button';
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
  const players = usePlayers(id);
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
  const frame = useFillHeight<HTMLElement>(!phone, 320);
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
  // to a command that stands there already.
  const atEnd = useRef(true);
  const total = rows.getTotalSize();
  useEffect(() => {
    if (atEnd.current && items.length > 0) rows.scrollToIndex(items.length - 1, { align: 'end' });
  }, [items.length, total, rows]);

  const marks = marksOf(
    items,
    (i) => rows.measurementsCache[i]?.start ?? 0,
    total,
    rows.scrollRect?.height ?? 0,
    now,
  );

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
  // On a phone the tracks are toggle buttons in one group (FB-24, FB-26).
  const track = (key: keyof Tracks, label: string, Icon: LucideIcon, color: string) =>
    phone ? (
      <Button
        variant="secondary"
        size="sm"
        aria-pressed={tracks[key]}
        onClick={() => flip(key)}
        className={cn(
          'flex-1 px-2 leading-tight whitespace-normal max-md:min-w-min',
          tracks[key] ? 'border-accent' : 'text-muted',
        )}
      >
        {label}
      </Button>
    ) : (
      <button
        type="button"
        aria-pressed={tracks[key]}
        onClick={() => flip(key)}
        className={cn(
          'flex min-h-9 items-center gap-1.5 rounded-md px-2.5 text-body',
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
      icon={!phone}
      onUse={(command) => {
        setInput(command);
        setWalk(-1);
      }}
    />
  );
  const templates = (
    <Button variant="secondary" size="sm" onClick={() => setTemplatesOpen(true)}>
      {t('templates.title')}
    </Button>
  );
  const several = (
    <Button variant="secondary" size="sm" onClick={() => setMultiOpen(true)}>
      {t('multi.open')}
    </Button>
  );
  const filterField = (
    <Input
      type="search"
      className="md:ml-auto md:h-9 md:w-55 md:text-body"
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
          // On a phone: the tracks in one row, the tools of equal width as
          // long as their texts fit, the filter in full width (FB-26, NFR-023).
          <div className="flex flex-col gap-2 border-b border-border p-3">
            <div role="group" aria-label={t('console.tracks')} className="flex flex-wrap gap-2">
              {trackList}
            </div>
            <div className="flex flex-wrap gap-2 [&>button]:min-w-min [&>button]:flex-1 [&>button]:basis-0 [&>button]:px-2 [&>button]:leading-tight [&>button]:whitespace-normal">
              {palette}
              {templates}
              {several}
            </div>
            {filterField}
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
            className="relative flex-1 [scrollbar-color:var(--control-border)_transparent] [scrollbar-width:thin] overflow-y-auto pt-1.5 pb-2.5 max-md:h-[60vh] max-md:min-h-72 max-md:scroll-mb-20"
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
          own={own}
          busy={send.isPending}
          onSend={onSend}
          offline={server.status !== 'connected'}
          user={me}
          tools={
            !phone && (
              <>
                {palette}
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
