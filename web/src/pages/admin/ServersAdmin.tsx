// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { plainText } from '@/lib/foreign';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { X } from 'lucide-react';
import { useRef, useState, type FormEvent, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { certNotice } from '@/lib/cert';
import { api, must, patchVersioned } from '@/api/client';
import { serversKey, useAgents, useProfiles, useServers, type Server } from '@/api/servers';
import { useSession } from '@/api/session';
import { outcome } from '@/api/users';
import type { components } from '@/api/schema';
import { ConfirmDialog } from '@/components/ConfirmDialog';
import { ActionBar } from '@/components/layout/ActionBar';
import { actionsColumn, DataTable, rowButton } from '@/components/layout/DataTable';
import { Field } from '@/components/layout/Field';
import { RequiredLegend } from '@/components/layout/RequiredLegend';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { reasonText } from '@/lib/admin';
import { topProfile } from '@/lib/profiles';
import { stripCodes } from '@/lib/serverpage';
import { cardStatus } from '@/lib/status';
import { usePhone, useReveal } from '@/lib/phone';
import { useShortcuts } from '@/lib/shortcuts';
import { useUndo, useUnsaved } from '@/lib/undo';
import { cn } from '@/lib/utils';
import { Card, Cards } from './Cards';
import { PhoneNote } from './PhoneNote';
import { ProfileList } from './ProfileList';
import { PageHeader } from '@/components/PageHeader';
import { roleOf } from '@/nav';
import { useZones } from '@/api/zones';
import { formatDateTime } from '@/lib/datetime';
import { useNote, type Say } from '@/lib/message';

type GamePort = components['schemas']['GamePort'];

const field = 'h-11 rounded-md border border-control bg-surface px-3 disabled:opacity-70';

function Note({ message }: { message: ReturnType<typeof useNote>[0] }) {
  if (!message) return null;
  return (
    <p
      role={message.ok ? 'status' : 'alert'}
      className={message.ok ? 'text-body text-ok' : 'text-body text-danger'}
    >
      {message.text}
    </p>
  );
}

interface Draft {
  name: string;
  // Ordered, top first (SRV-008, CAT-007).
  profile_ids: string[];
  host: string;
  port: string;
  password: string;
  agent_id: string;
  container_name: string;
  ownPorts: boolean;
  game_ports: GamePort[];
  // The certificate to trust (protocol http-api, PROT-003); set from the
  // connection test, sent with save.
  tls_fingerprint: string;
}

// Seen is the certificate the last connection test read.
interface Seen {
  fingerprint: string;
  notAfter?: string;
}

// groupFingerprint shows a SHA-256 in hex as pairs, easier to compare.
const groupFingerprint = (fp: string) => fp.match(/.{1,2}/g)?.join(':') ?? fp;

const draftOf = (s?: Server): Draft => ({
  name: s?.name ?? '',
  profile_ids: s?.profile_ids ?? [],
  host: s?.host ?? '',
  port: s?.port ? String(s.port) : '',
  password: '',
  agent_id: s?.agent_id ?? '',
  container_name: s?.container_name ?? '',
  ownPorts: s?.game_ports_override ?? false,
  game_ports: s?.game_ports ?? [],
  tls_fingerprint: s?.tls_fingerprint ?? '',
});

// The texts of the secret: what the game calls it.
const secretText = {
  rcon: {
    first: 'servers.password',
    change: 'servers.newPassword',
    again: 'servers.saveAsNewPassword',
  },
  token: {
    first: 'servers.apiToken',
    change: 'servers.newApiToken',
    again: 'servers.saveAsNewToken',
  },
  admin: {
    first: 'servers.adminPassword',
    change: 'servers.newAdminPassword',
    again: 'servers.saveAsNewAdminPassword',
  },
} as const;

// ServerPanel creates or changes a server (SRV-001, SRV-005): only the
// RCON admin; a server admin may change only the profile list of a server
// in his scope (SRV-008), the backend checks it; a phone sees it read-only.
// The password is only set, never shown. Agent and container come from the agent's list
// (revision 2.4 candidate 22). The panel stays open after creating: Save changes the server just created,
// Save as New creates another one from the form (UI-017).
function ServerPanel({
  server: opened,
  canEdit,
  canEditProfiles,
  canSeeAgents,
  onClose,
}: {
  server?: Server;
  canEdit: boolean;
  canEditProfiles: boolean;
  canSeeAgents: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const { saved, saving } = useUndo();
  const profiles = useProfiles();
  const agents = useAgents(canSeeAgents);
  const panel = useReveal<HTMLElement>();
  // made is the server this panel created last; Save then changes it.
  const [made, setMade] = useState<Server>();
  const server = opened ?? made;
  const [d, setD] = useState<Draft>(() => draftOf(server));
  const [message, setMessage] = useNote();
  const [conflict, setConflict] = useState(false);
  const [removing, setRemoving] = useState(false);
  const [testing, setTesting] = useState(false);
  const [seen, setSeen] = useState<Seen | null>(null);
  const [base, setBase] = useState(server);
  // One create at a time: a second click while one is pending sends nothing.
  const busy = useRef(false);
  const [pending, setPending] = useState(false);
  const form = useRef<HTMLFormElement>(null);
  useUnsaved(JSON.stringify(d) !== JSON.stringify(draftOf(base)));
  const containers = useQuery({
    queryKey: ['agent-containers', d.agent_id],
    queryFn: async () =>
      must(await api.GET('/agents/{id}/containers', { params: { path: { id: d.agent_id } } })),
    enabled: canSeeAgents && !!d.agent_id,
  });
  const set = (p: Partial<Draft>) => setD((x) => ({ ...x, ...p }));
  const profileIds = (x: Draft) => (x.profile_ids.length ? x.profile_ids : undefined);
  // A server admin sends the profile list alone (SRV-008).
  const bodyOf = (x: Draft) => (canEdit ? fullBody(x) : { profile_ids: profileIds(x) });
  const fullBody = (x: Draft) => ({
    name: x.name.trim(),
    profile_ids: profileIds(x),
    host: x.host.trim(),
    port: x.port ? Number(x.port) : undefined,
    password: x.password || undefined,
    agent_id: x.agent_id,
    container_name: x.agent_id ? x.container_name : '',
    game_ports: x.ownPorts ? x.game_ports : [],
    tls_fingerprint: x.tls_fingerprint || undefined,
  });
  const body = () => fullBody(d);
  // The protocol of the top profile decides the form (D-074).
  const top = (profiles.data ?? []).find((p) => p.id === d.profile_ids[0]);
  const httpApi = top?.protocol === 'http-api';
  // Without TLS an API takes a password and has no certificate (D-415).
  const plainApi = httpApi && !!top?.unencrypted;
  const tokenApi = httpApi && !plainApi;
  const secret = tokenApi ? 'token' : plainApi ? 'admin' : 'rcon';

  // Tests what is in the form without saving it (SRV-007).
  const testConnection = async () => {
    setTesting(true);
    setMessage(null);
    setSeen(null);
    let result = '';
    const r = await outcome(server?.id ?? 'new', async () => {
      const { host, port, profile_ids, password, tls_fingerprint } = body();
      const res = must(
        await api.POST('/servers/test-connection', {
          body: { server_id: server?.id, host, port, profile_ids, password, tls_fingerprint },
        }),
      );
      result = res.result;
      if (res.fingerprint) setSeen({ fingerprint: res.fingerprint, notAfter: res.not_after });
    });
    setTesting(false);
    // A server with an HTTPS API checks a token, not a password.
    const key =
      tokenApi && (result === 'ok' || result === 'auth_failed') ? `${result}_token` : result;
    setMessage(
      r.ok
        ? { ok: result === 'ok', text: (t) => t(`servers.testResult.${key}`) }
        : { ok: false, text: (t) => reasonText(t, r) },
    );
  };

  // once runs a write unless another one of this panel is pending.
  const once = async (run: () => Promise<void>) => {
    if (busy.current) return;
    busy.current = true;
    setPending(true);
    try {
      await run();
    } finally {
      busy.current = false;
      setPending(false);
    }
  };
  // create sends the form as a new server and keeps the panel on it; the
  // password field starts empty again, it is never taken from the answer.
  const create = async (done: (name: string) => Say) => {
    let created = null as Server | null;
    const r = await saving(
      outcome('new', async () => {
        created = must(await api.POST('/servers', { body: body() }));
      }),
    );
    void qc.invalidateQueries({ queryKey: serversKey });
    if (!r.ok || !created) {
      setMessage({ ok: false, text: (t) => reasonText(t, r) });
      return;
    }
    const s: Server = created;
    setMade(s);
    setBase(s);
    setD(draftOf(s));
    setConflict(false);
    setSeen(null);
    setMessage({ ok: true, text: done(s.name) });
  };
  const createAgain = () => {
    if (busy.current || !form.current?.reportValidity()) return;
    if (!d.password) {
      setMessage({
        ok: false,
        text: (t) => t(secretText[secret].again),
      });
      return;
    }
    void once(() => create((name) => (t) => t('servers.savedAsNew', { name })));
  };

  const save = (e: FormEvent) => {
    e.preventDefault();
    void once(() =>
      server ? change(server) : create((name) => (t) => t('servers.createdStay', { name })),
    );
  };
  // Save goes out at once; Undo sends the previous state, but never for a
  // new password: the old one is not known here (D-048). Host and port
  // keep the stored password, so they can be undone (D-050).
  const write = async (id: string, from: Server, next: Draft) => {
    let done = null as Server | null;
    const r = await saving(
      outcome(id, async () => {
        done = must(
          await patchVersioned('/servers/{id}', from.version, {
            path: { id },
            body: bodyOf(next),
          }),
        );
      }),
    );
    if (r.reason === 'conflict') {
      setConflict(true);
      setMessage({ ok: false, text: (t) => t('admin.conflict') });
      return null;
    }
    setMessage(
      r.ok
        ? { ok: true, text: (t) => t('admin.saved') }
        : { ok: false, text: (t) => reasonText(t, r) },
    );
    if (done) {
      setBase(done);
      setD(draftOf(done));
    }
    void qc.invalidateQueries({ queryKey: serversKey });
    return done;
  };
  const change = async (s: Server) => {
    const before = base ?? s;
    const old = draftOf(before);
    const credentials = !!d.password;
    const after = await write(s.id, before, d);
    if (!after) return;
    const label: Say = (t) => t('servers.undo.changed', { name: after.name });
    if (credentials) saved(label);
    else saved(label, () => void write(s.id, after, old));
  };

  const off = !canEdit || conflict;
  const mayProfiles = canEdit || (canEditProfiles && !!server);
  return (
    <aside
      ref={panel}
      aria-label={t('admin.panel', { name: server?.name ?? t('servers.new') })}
      className="flex w-full flex-col gap-stack rounded-lg border border-border bg-surface p-card xl:w-[28rem]"
    >
      <div className="flex items-start justify-between gap-3">
        <h2 className="wrap-anywhere md:truncate text-section-title font-semibold">
          <bdi>{server?.name ?? t('servers.new')}</bdi>
        </h2>
        <Button variant="quiet" size="sm" aria-label={t('admin.closePanel')} onClick={onClose}>
          <X aria-hidden className="size-4" />
        </Button>
      </div>
      {server?.credentials && server.credentials !== 'ok' && (
        <p className="text-body text-warn">{t(`servers.credentials.${server.credentials}`)}</p>
      )}
      <form ref={form} onSubmit={save} className="flex flex-col gap-stack">
        <Field label={t('servers.name')} required>
          {(c) => (
            <Input
              {...c}
              disabled={off}
              value={d.name}
              onChange={(e) => set({ name: e.target.value })}
              required
            />
          )}
        </Field>
        <ProfileList
          ids={d.profile_ids}
          profiles={profiles.data ?? []}
          disabled={!mayProfiles || conflict}
          onChange={(profile_ids) => {
            setMessage(null);
            set({ profile_ids });
          }}
        />
        {/* Host and RCON port come for the RCON admin only (D-056). */}
        {(canEdit || server?.host !== undefined) && (
          <div className="grid grid-cols-[1fr_7rem] gap-2">
            <Field label={t('servers.host')} required>
              {(c) => (
                <Input
                  {...c}
                  disabled={off}
                  value={d.host}
                  onChange={(e) => set({ host: e.target.value })}
                  required
                />
              )}
            </Field>
            <Field label={httpApi ? t('servers.apiPort') : t('servers.port')}>
              {(c) => (
                <Input
                  {...c}
                  type="number"
                  min={1}
                  max={65535}
                  disabled={off}
                  value={d.port}
                  onChange={(e) => set({ port: e.target.value })}
                />
              )}
            </Field>
          </div>
        )}
        {canEdit && (
          <Field
            required={!server}
            hint={tokenApi && t('servers.apiTokenHint')}
            label={t(server ? secretText[secret].change : secretText[secret].first)}
          >
            {(c) => (
              <Input
                {...c}
                type="password"
                autoComplete="new-password"
                disabled={off}
                required={!server}
                placeholder={server ? t('servers.unchanged') : ''}
                value={d.password}
                onChange={(e) => set({ password: e.target.value })}
              />
            )}
          </Field>
        )}
        {canEdit && top?.unencrypted && (
          <p className="text-hint text-warn" data-testid="unencrypted">
            {t('servers.unencrypted')}
          </p>
        )}
        {tokenApi && (
          <CertificateBlock
            trusted={d.tls_fingerprint}
            stored={base?.tls_fingerprint}
            notAfter={base?.tls_fingerprint === d.tls_fingerprint ? base?.tls_not_after : undefined}
            seen={seen}
            canTrust={!off}
            onTrust={(fp) => set({ tls_fingerprint: fp })}
          />
        )}
        <Field label={t('servers.agent')}>
          {(c) => (
            <select
              {...c}
              className={field}
              disabled={off}
              value={d.agent_id}
              onChange={(e) => set({ agent_id: e.target.value, container_name: '' })}
            >
              <option value="">{t('servers.noAgent')}</option>
              {(agents.data ?? [])
                .filter((a) => a.status === 'active' || a.id === d.agent_id)
                .map((a) => (
                  <option key={a.id} value={a.id}>
                    {plainText(a.name)}
                  </option>
                ))}
              {!canSeeAgents && d.agent_id && (
                <option value={d.agent_id}>{t('servers.agentSet')}</option>
              )}
            </select>
          )}
        </Field>
        {d.agent_id && (
          // One server per container (D-105); the backend refuses a second.
          <Field label={t('servers.container')} required hint={t('servers.containerOnce')}>
            {(c) => (
              <select
                {...c}
                className={field}
                disabled={off}
                value={d.container_name}
                onChange={(e) => set({ container_name: e.target.value })}
                required
              >
                <option value="">{t('servers.choose')}</option>
                {(containers.data?.items ?? []).map((c) => (
                  <option key={c.name} value={c.name}>
                    {t('servers.containerOption', {
                      name: plainText(stripCodes(c.name)),
                      state: c.state,
                    })}
                  </option>
                ))}
                {d.container_name &&
                  !(containers.data?.items ?? []).some((c) => c.name === d.container_name) && (
                    <option value={d.container_name}>{plainText(d.container_name)}</option>
                  )}
              </select>
            )}
          </Field>
        )}
        {containers.data && !containers.data.connected && (
          <p className="text-body text-warn">{t('servers.agentAway')}</p>
        )}
        <label className="flex items-center gap-2 text-body">
          <input
            type="checkbox"
            disabled={off}
            checked={d.ownPorts}
            onChange={(e) => set({ ownPorts: e.target.checked })}
          />
          {t('servers.ownPorts')}
        </label>
        {d.ownPorts && (
          <div className="flex flex-col gap-2">
            {d.game_ports.map((p, i) => (
              <div key={i} className="grid grid-cols-[6rem_5rem_1fr_auto] gap-2">
                <Input
                  type="number"
                  aria-label={t('servers.portNumber')}
                  disabled={off}
                  value={p.port}
                  onChange={(e) =>
                    set({
                      game_ports: d.game_ports.map((x, j) =>
                        j === i ? { ...x, port: Number(e.target.value) } : x,
                      ),
                    })
                  }
                />
                <select
                  aria-label={t('servers.proto')}
                  className={field}
                  disabled={off}
                  value={p.proto}
                  onChange={(e) =>
                    set({
                      game_ports: d.game_ports.map((x, j) =>
                        j === i ? { ...x, proto: e.target.value as GamePort['proto'] } : x,
                      ),
                    })
                  }
                >
                  <option value="tcp">tcp</option>
                  <option value="udp">udp</option>
                </select>
                <Input
                  aria-label={t('servers.portName')}
                  disabled={off}
                  value={p.name}
                  onChange={(e) =>
                    set({
                      game_ports: d.game_ports.map((x, j) =>
                        j === i ? { ...x, name: e.target.value } : x,
                      ),
                    })
                  }
                />
                <Button
                  type="button"
                  variant="quiet"
                  size="sm"
                  disabled={off}
                  aria-label={t('admin.removeItem', { name: String(p.port) })}
                  onClick={() => set({ game_ports: d.game_ports.filter((_, j) => j !== i) })}
                >
                  <X aria-hidden className="size-4" />
                </Button>
              </div>
            ))}
            {!off && (
              <Button
                type="button"
                variant="secondary"
                size="sm"
                className="self-start"
                onClick={() =>
                  set({
                    game_ports: [...d.game_ports, { port: 25565, proto: 'tcp', name: 'game' }],
                  })
                }
              >
                {t('servers.addPort')}
              </Button>
            )}
          </div>
        )}
        <Note message={message} />
        {canEdit && <RequiredLegend />}
        {mayProfiles && (
          <ActionBar>
            {canEdit && server && (
              <Button
                type="button"
                variant="secondary"
                className="mr-auto border-danger text-danger"
                onClick={() => setRemoving(true)}
              >
                {t('servers.delete')}
              </Button>
            )}
            {!conflict && (
              <Button type="submit" disabled={pending}>
                {server ? t('servers.save') : t('servers.create')}
              </Button>
            )}
            {canEdit && made && !conflict && (
              <Button type="button" variant="secondary" disabled={pending} onClick={createAgain}>
                {t('servers.saveAsNew')}
              </Button>
            )}
            {canEdit && !conflict && (
              <Button
                type="button"
                variant="secondary"
                disabled={testing || !d.host.trim()}
                onClick={() => void testConnection()}
              >
                {t('servers.testConnection')}
              </Button>
            )}
            {conflict && (
              <Button
                type="button"
                variant="secondary"
                onClick={async () => {
                  const fresh = (
                    await qc.fetchQuery({
                      queryKey: serversKey,
                      staleTime: 0,
                      queryFn: async () => must(await api.GET('/servers')).items,
                    })
                  ).find((s) => s.id === server?.id);
                  setBase(fresh);
                  setD(draftOf(fresh));
                  setConflict(false);
                  setMessage(null);
                }}
              >
                {t('admin.reload')}
              </Button>
            )}
          </ActionBar>
        )}
      </form>
      {server && (
        <ConfirmDialog
          open={removing}
          title={t('servers.deleteTitle', { name: server.name })}
          text={t('servers.deleteText')}
          action={t('servers.delete')}
          onClose={() => setRemoving(false)}
          onConfirm={async () => {
            setRemoving(false);
            const r = await outcome(server.id, async () =>
              must(await api.DELETE('/servers/{id}', { params: { path: { id: server.id } } })),
            );
            void qc.invalidateQueries({ queryKey: serversKey });
            if (r.ok) onClose();
            else setMessage({ ok: false, text: (t) => reasonText(t, r) });
          }}
        />
      )}
    </aside>
  );
}

// ServersAdminPage lists the servers with their zone (SRV-001, Design
// 9.6): the RCON admin creates and changes them, a server admin reads those
// in his scope (Design 6.2); a phone only reads (UI-012).
export function ServersAdminPage({ tabs }: { tabs?: ReactNode } = {}) {
  const { t } = useTranslation();
  const { data: session } = useSession();
  const phone = usePhone();
  // Agents, host and RCON port: the RCON admin only (D-056).
  const canSeeAgents = session?.user.role === 'rcon_admin';
  const canEdit = canSeeAgents && !phone;
  // A server admin changes the profile list of the servers in his scope;
  // the list shows only those (SRV-008, Design 6.2).
  const canEditProfiles = !!session && roleOf(session) === 'server_admin' && !phone;
  const servers = useServers();
  const zones = useZones();
  const profiles = useProfiles();
  const [open, setOpen] = useState<{ kind: 'server'; id: string } | null>(null);
  // Each New server opens a fresh form, also after a create kept the panel
  // open with Save as New (UI-017).
  const [fresh, setFresh] = useState(0);
  const { guard } = useUndo();
  const [q, setQ] = useState('');
  useShortcuts({ Escape: () => guard(() => setOpen(null)) });
  const all = servers.data ?? [];
  const needle = q.trim().toLowerCase();
  const shown = all.filter(
    (s) =>
      !needle || s.name.toLowerCase().includes(needle) || s.host?.toLowerCase().includes(needle),
  );
  const profileName = (ids?: string[]) => topProfile(t, ids, profiles.data ?? []);
  const zoneName = (s: Server) =>
    (zones.data ?? []).find((z) => !z.is_unassigned && z.server_ids.includes(s.id))?.name ?? '';
  const current =
    open?.kind === 'server' && open.id !== 'new' ? all.find((s) => s.id === open.id) : undefined;

  return (
    <div className="flex flex-col gap-4 xl:flex-row xl:items-start">
      <div className="flex min-w-0 flex-1 flex-col gap-6">
        <PageHeader
          title={t('nav.manageServers')}
          description={t(
            canEdit
              ? 'servers.explainAdmin'
              : canEditProfiles
                ? 'servers.explainProfiles'
                : 'servers.explainRead',
          )}
          tabs={tabs}
        />

        <PhoneNote />

        {/* Title, tabs, then the filter and the buttons (D-216). */}
        <div className="flex flex-wrap items-center justify-between gap-3">
          <Input
            type="search"
            className="w-full sm:w-72"
            placeholder={t('servers.search')}
            aria-label={t('servers.searchLabel')}
            value={q}
            onChange={(e) => setQ(e.target.value)}
          />
          {canEdit && (
            <Button
              onClick={() =>
                guard(() => {
                  setFresh((n) => n + 1);
                  setOpen({ kind: 'server', id: 'new' });
                })
              }
            >
              {t('servers.new')}
            </Button>
          )}
        </div>

        {phone ? (
          <Cards label={t('nav.servers')}>
            {shown.map((s) => (
              <Card
                key={s.id}
                mono
                title={<bdi>{s.name}</bdi>}
                selected={open?.id === s.id}
                onOpen={() => guard(() => setOpen({ kind: 'server', id: s.id }))}
                facts={[
                  { label: t('admin.statusLabel'), value: t(`status.${cardStatus(s)}`) },
                  { label: t('servers.profile'), value: profileName(s.profile_ids) },
                ]}
              />
            ))}
          </Cards>
        ) : (
          <DataTable
            label={t('nav.servers')}
            rows={shown}
            rowKey={(s) => s.id}
            rowProps={(s) => ({ className: cn(open?.id === s.id && 'bg-surface-raised') })}
            columns={[
              {
                key: 'id',
                header: t('servers.id'),
                className: 'font-mono text-muted',
                cell: (s) => s.number,
              },
              {
                key: 'name',
                header: t('servers.name'),
                cell: (s) => (
                  <>
                    <bdi className="font-mono">{s.name}</bdi>
                    {s.credentials && s.credentials !== 'ok' && (
                      <span className="ml-2 text-hint text-warn">
                        {t(`servers.credentialsShort.${s.credentials}`)}
                      </span>
                    )}
                  </>
                ),
              },
              {
                key: 'profile',
                header: t('servers.profile'),
                cell: (s) => <bdi>{profileName(s.profile_ids)}</bdi>,
              },
              ...(canSeeAgents
                ? [
                    {
                      key: 'address',
                      header: t('servers.address'),
                      className: 'font-mono',
                      cell: (s: (typeof shown)[number]) => (
                        <bdi>{s.host ? `${s.host}:${s.port ?? ''}` : ''}</bdi>
                      ),
                    },
                  ]
                : []),
              {
                key: 'container',
                header: t('servers.container'),
                className: 'font-mono',
                cell: (s) => <bdi>{s.container_name ?? ''}</bdi>,
              },
              { key: 'zone', header: t('servers.zone'), cell: (s) => <bdi>{zoneName(s)}</bdi> },
              // The name is text; Edit opens the details (FB-24, D-300).
              actionsColumn<Server>('', (s) => (
                <Button
                  variant="secondary"
                  size="sm"
                  className={rowButton}
                  onClick={() => guard(() => setOpen({ kind: 'server', id: s.id }))}
                >
                  {t(canEdit || canEditProfiles ? 'servers.edit' : 'servers.view')}
                </Button>
              )),
            ]}
          />
        )}
      </div>
      {open?.kind === 'server' && (open.id === 'new' || current) && (
        <ServerPanel
          key={open.id === 'new' ? `new-${fresh}` : open.id}
          server={current}
          canEdit={canEdit}
          canEditProfiles={canEditProfiles}
          canSeeAgents={canSeeAgents}
          onClose={() => guard(() => setOpen(null))}
        />
      )}
    </div>
  );
}

// CertificateBlock shows the trusted certificate of a server with an
// HTTPS API, its end of validity with the warning 30 days before, and the
// certificate the last connection test read with "Trust this certificate"
// (PROT-003, D-071, D-072). Trusting only sets the draft; save sends it.
function CertificateBlock({
  trusted,
  stored,
  notAfter,
  seen,
  canTrust,
  onTrust,
}: {
  trusted: string;
  stored?: string;
  notAfter?: string;
  seen: Seen | null;
  canTrust: boolean;
  onTrust: (fp: string) => void;
}) {
  const { t, i18n } = useTranslation();
  const notice = certNotice(notAfter, new Date());
  return (
    <div className="flex flex-col gap-1.5 rounded-md border border-border p-3 text-body">
      <p className="font-medium">{t('servers.trustedCertificate')}</p>
      {trusted ? (
        <code className="font-mono text-hint wrap-anywhere" data-testid="trusted-fingerprint">
          {groupFingerprint(trusted)}
        </code>
      ) : (
        <p className="text-hint text-muted">–</p>
      )}
      {trusted && trusted !== stored && (
        <p className="text-hint text-warn">{t('servers.trustPending')}</p>
      )}
      {trusted && trusted === stored && (
        <p className="text-hint text-muted">
          {notAfter
            ? t('servers.validUntil', { date: formatDateTime(notAfter, i18n.language) })
            : t('servers.validUnknown')}
        </p>
      )}
      {notice && notAfter && (
        <p
          role="status"
          className={notice === 'expired' ? 'text-hint text-danger' : 'text-hint text-warn'}
        >
          {t(notice === 'expired' ? 'servers.certExpired' : 'servers.certSoon', {
            date: formatDateTime(notAfter, i18n.language),
          })}
        </p>
      )}
      {seen && seen.fingerprint !== trusted && (
        <>
          <p className="mt-1 font-medium">{t('servers.shownCertificate')}</p>
          <code className="font-mono text-hint wrap-anywhere" data-testid="seen-fingerprint">
            {groupFingerprint(seen.fingerprint)}
          </code>
          {seen.notAfter && (
            <p className="text-hint text-muted">
              {t('servers.validUntil', { date: formatDateTime(seen.notAfter, i18n.language) })}
            </p>
          )}
          {canTrust && (
            <Button
              type="button"
              variant="secondary"
              size="sm"
              className="self-start"
              onClick={() => onTrust(seen.fingerprint)}
            >
              {t('servers.trust')}
            </Button>
          )}
        </>
      )}
    </div>
  );
}
