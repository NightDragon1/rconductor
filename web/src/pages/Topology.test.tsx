// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { fireEvent, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { agentsKey, serversKey, type Server } from '@/api/servers';
import { sessionKey } from '@/api/session';
import { formatDateTime } from '@/lib/datetime';
import { layoutTopology, nodeHeight } from '@/lib/topology';
import { renderPage, setLanguage, unmarked } from '@/test/render';
import { TopologyPage } from './Topology';

const now = new Date().toISOString();

function session(role: string) {
  return {
    user: { id: 'u0', pseudonym: 'me', role },
    expires_at: now,
    must_change_password: false,
    ui: { shortcuts_enabled: false, supporters_enabled: true, supporters_allowed: true },
    panel_version: '1.2.0',
  };
}

const container = (connected: boolean) => ({
  name: 'mc',
  state: 'running',
  restart_count: 0,
  restart_loop: false,
  stale: false,
  agent_connected: connected,
});

const gb = 2 ** 30;
const hostLoad = {
  cpu_load: 18,
  mem_bytes: 16 * gb,
  mem_total: 64 * gb,
  cpu_overloaded: false,
  mem_overloaded: false,
  stale: false,
};

const servers: Server[] = [
  {
    number: 1,
    id: 's1',
    name: 'alpha',
    groups: ['g1'],
    status: 'connected',
    status_since: now,
    version: 'v',
    agent_id: 'a1',
    host_group: { key: 'k1', display_name: 'Rack <i>A</i>' },
    runtime: {
      kind: 'runtime',
      server_id: 's1',
      container: { ...container(true), host: hostLoad },
    },
  },
  {
    number: 2,
    id: 's2',
    name: 'beta',
    groups: [],
    status: 'connected',
    status_since: now,
    version: 'v',
    agent_id: 'a2',
    runtime: { kind: 'runtime', server_id: 's2', container: container(false) },
  },
  {
    number: 3,
    id: 's3',
    name: 'gamma',
    groups: [],
    status: 'offline',
    status_since: now,
    version: 'v',
  },
];
const agents = [
  {
    id: 'a1',
    name: 'host-1',
    remote: '10.0.0.5',
    status: 'active',
    version: '1.2.3',
    connected: true,
    display_name: 'Rack <i>A</i>',
    docker_host: { name: '<b>nas</b>', ip: '192.168.1.5' },
  },
  {
    id: 'a2',
    name: 'host-2',
    remote: '10.0.0.9',
    status: 'active',
    version: '1.1.0',
    connected: false,
    docker_host: { name: 'box' },
  },
];

function data(role: string) {
  return [
    [sessionKey, session(role)],
    [serversKey, servers],
    [agentsKey, agents],
  ] as [readonly unknown[], unknown][];
}

// The hosts list, its branches (host with its servers) and the node of a
// host: the link to the agent for the RCON admin.
const hosts = () => screen.getByRole('list', { name: 'Hosts' });
const branches = () => [...hosts().children] as [HTMLElement, HTMLElement, HTMLElement];
// edge is the status line on the left of a node (UI-029).
const edge = (node: Element | null | undefined) =>
  node?.querySelector(':scope > [data-edge]')?.className;
const agentLink = (id: string) =>
  hosts().querySelector(`a[href="/admin/agents#${id}"]`) as HTMLElement;

describe('topology (UI-010)', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('shows the tree panel → hosts → servers, one branch per host', async () => {
    setLanguage('en');
    await renderPage(TopologyPage, data('rcon_admin'));
    expect(document.body.textContent).toContain('Panel');
    expect(document.body.textContent).toContain('1.2.0 · :8080 web · :8443 agents');
    // One branch per host, the servers without agent last; each branch
    // holds its host node and the list of its servers.
    const bs = branches();
    expect(bs.map((b) => b.tagName)).toEqual(['LI', 'LI', 'LI']);
    const serversOf = (b: HTMLElement) =>
      within(b.querySelector('ul') as HTMLElement)
        .getAllByRole('link')
        .map((a) => a.querySelector('bdi')?.textContent);
    expect(serversOf(bs[0])).toEqual(['alpha']);
    expect(serversOf(bs[1])).toEqual(['beta']);
    expect(serversOf(bs[2])).toEqual(['gamma']);
    expect(bs[0].contains(agentLink('a1'))).toBe(true);
    expect(bs[1].contains(agentLink('a2'))).toBe(true);
    expect(bs[2].textContent).toContain('Without agent');
  });

  it('gives the RCON admin name, agent version and state in the node, linked to the agent', async () => {
    setLanguage('en');
    await renderPage(TopologyPage, data('rcon_admin'));
    const one = agentLink('a1');
    // The display name as text (SEC-006, D-089), then agent version and state.
    expect(one.textContent).toBe(
      'Rack <i>A</i>Agent 1.2.3 · connected · 1 serverCPU18 %RAM16.0 / 64.0 GB',
    );
    expect(one.querySelector('i')).toBeNull();
    expect(within(one).getByText('connected').className).toContain('text-ok');
    const two = agentLink('a2');
    expect(two.textContent).toContain('Host 1');
    expect(two.textContent).toContain('Agent 1.1.0 · disconnected');
    expect(within(two).getByText('disconnected').className).toContain('text-danger');
    // Neither agent ID nor host name nor address in the node.
    for (const [node, name, addr] of [
      [one, 'host-1', '10.0.0.5'],
      [two, 'host-2', '10.0.0.9'],
    ] as const) {
      expect(node.textContent).not.toContain(name);
      expect(node.textContent).not.toContain(addr);
      expect(node.textContent).not.toMatch(/\ba[12]\b/);
    }
  });

  it('shows the servers as cards with the status colour, linked to the server', async () => {
    setLanguage('en');
    await renderPage(TopologyPage, data('rcon_admin'));
    const alpha = within(hosts()).getByRole('link', { name: 'alpha' });
    expect(alpha.getAttribute('href')).toBe('/consoles/s1');
    expect(alpha.querySelector('bdi')?.className).toContain('font-mono');
    const card = alpha.parentElement as HTMLElement;
    expect(edge(card)).toContain('bg-ok');
    expect(card.className).not.toMatch(/border-l-/);
    expect(within(card).getByText('running').className).toContain('text-ok');
    const gamma = within(hosts()).getByRole('link', { name: 'gamma' }).parentElement as HTMLElement;
    expect(edge(gamma)).toContain('bg-danger');
    expect(within(gamma).getByText('offline').className).toContain('text-danger');
  });

  it('colours each server status by its tone (UI-004)', async () => {
    setLanguage('en');
    const one = (id: string, c: Record<string, unknown>): Server => ({
      ...(servers[0] as Server),
      id,
      name: id,
      runtime: { kind: 'runtime', server_id: id, container: { ...container(true), ...c } },
    });
    const list = [
      one('h', { health: 'healthy' }),
      one('u', { health: 'unhealthy' }),
      one('st', { health: 'starting' }),
      one('r', { state: 'restarting' }),
      one('x', { state: 'exited' }),
    ];
    await renderPage(TopologyPage, [
      [sessionKey, session('rcon_admin')],
      [serversKey, list],
      [agentsKey, agents],
    ]);
    for (const [id, status, tone] of [
      ['h', 'healthy', 'ok'],
      ['u', 'unhealthy', 'danger'],
      ['st', 'starting', 'warn'],
      ['r', 'restarting', 'warn'],
      ['x', 'stopped', 'muted'],
    ] as const) {
      const card = within(hosts()).getByRole('link', { name: id }).parentElement as HTMLElement;
      const line = within(card).getByText(status);
      expect(line.className).toContain(`text-${tone}`);
      expect(edge(card)).toContain(tone === 'muted' ? 'bg-control' : `bg-${tone}`);
    }
  });

  it('warns of an agent older than the panel with a status line', async () => {
    setLanguage('en');
    await renderPage(TopologyPage, data('rcon_admin'));
    const old = agentLink('a2');
    expect(old.textContent).toContain('Agent older than panel');
    expect(edge(old)).toContain('bg-warn');
    expect(agentLink('a1').textContent).not.toContain('older');
    expect(edge(agentLink('a1'))).toContain('bg-ok');
    expect(screen.getAllByText('Agent older than panel')).toHaveLength(1);
  });

  it('counts the servers of each host in its card (FB-15)', async () => {
    setLanguage('en');
    const two = { ...(servers[0] as Server), id: 's4', name: 'delta' };
    await renderPage(TopologyPage, [
      [sessionKey, session('rcon_admin')],
      [serversKey, [...servers, two]],
      [agentsKey, agents],
    ]);
    expect(agentLink('a1').textContent).toContain('2 servers');
    expect(agentLink('a2').textContent).toContain('1 server');
    expect(branches()[2].textContent).toContain('Without agent1 server');
  });

  it('gives a host three lines, the warning a fourth (D-356)', async () => {
    setLanguage('en');
    await renderPage(TopologyPage, data('rcon_admin'));
    const lines = (el: Element) =>
      [...el.children].filter((c) => !c.matches('[data-edge]')).map((c) => c.textContent);
    // Host 1: name, then agent, state and count in one line, then the load.
    expect(lines(agentLink('a1'))).toHaveLength(3);
    expect(lines(agentLink('a1'))[1]).toMatch(/^Agent .+ · .+ · 1 server$/);
    expect(lines(agentLink('a1'))[2]).toBe('CPU18 %RAM16.0 / 64.0 GB');
    // Host 2 sends no host load and has an older agent: a dash each.
    expect(lines(agentLink('a2'))).toHaveLength(4);
    expect(lines(agentLink('a2')).slice(2)).toEqual(['CPU–RAM–', 'Agent older than panel']);
  });

  // AGT-018: bars, warning colour and stale values as at the servers.
  it('shows the load of a host with the bars of the servers', async () => {
    setLanguage('en');
    const withHost = (host: object) => [
      [sessionKey, session('server_admin')],
      [
        serversKey,
        [
          {
            ...(servers[0] as Server),
            runtime: { kind: 'runtime', server_id: 's1', container: { ...container(true), host } },
          },
        ],
      ],
    ];
    const show = async (host: object) => {
      const { unmount } = await renderPage(
        TopologyPage,
        withHost(host) as [readonly unknown[], unknown][],
      );
      const node = branches()[0].firstElementChild as HTMLElement;
      const fact = (name: string) => within(node).getByText(name).parentElement as HTMLElement;
      const out = ['CPU', 'RAM'].map((n) => ({
        text: fact(n).textContent,
        width: fact(n).querySelector<HTMLElement>('[data-bar] > *')?.style.width,
        warn: fact(n).querySelector('[data-value]')?.className.includes('text-warn'),
      }));
      unmount();
      return out;
    };
    // 60 of 64 GB are 93.75 %.
    expect(
      await show({ ...hostLoad, cpu_load: 93, mem_bytes: 60 * gb, mem_overloaded: true }),
    ).toEqual([
      { text: 'CPU93 %', width: '93%', warn: false },
      { text: 'RAM60.0 / 64.0 GB', width: '93.75%', warn: true },
    ]);
    expect((await show({ ...hostLoad, stale: true })).map((f) => f.text)).toEqual(['CPU–', 'RAM–']);
  });

  it('shows the RCON admin a host without servers, from the agents (AGT-018)', async () => {
    setLanguage('en');
    const idle = { ...agents[0], id: 'a3', display_name: 'Attic', host: hostLoad };
    const revoked = { ...idle, id: 'a4', display_name: 'Gone', status: 'revoked' };
    const all = (role: string, list: Server[]) =>
      [
        [sessionKey, session(role)],
        [serversKey, list],
        [agentsKey, [...agents, idle, revoked]],
      ] as [readonly unknown[], unknown][];
    const first = await renderPage(TopologyPage, all('rcon_admin', servers));
    expect(agentLink('a3').textContent).toBe(
      'AtticAgent 1.2.3 · connected · 0 serversCPU18 %RAM16.0 / 64.0 GB',
    );
    expect(agentLink('a4')).toBeNull();
    first.unmount();
    // Also while there is no server at all.
    const none = await renderPage(TopologyPage, all('rcon_admin', []));
    expect(agentLink('a3')).toBeTruthy();
    none.unmount();
    await renderPage(TopologyPage, all('server_admin', servers));
    expect(document.body.textContent).not.toContain('Attic');
  });

  it('places panel, hosts and servers by the layout function (FB-15)', async () => {
    setLanguage('en');
    await renderPage(TopologyPage, data('rcon_admin'));
    // jsdom has no width: the layout of the bare row, hosts in their order;
    // host 1 has no warning, host 2 one; every server node has the height
    // of four lines, whatever it knows (D-355).
    const l = layoutTopology(
      [
        { host: nodeHeight(3), servers: [nodeHeight(4)] },
        { host: nodeHeight(4), servers: [nodeHeight(4)] },
        { host: nodeHeight(2), servers: [nodeHeight(4)] },
      ],
      0,
    );
    const at = (el: Element) => {
      const st = (el as HTMLElement).style;
      return [st.left, st.top];
    };
    const px = (x: number) => `${x}px`;
    expect(at(document.querySelector('[data-node="panel"]') as Element)).toEqual([
      px(l.panel.x),
      px(l.panel.y),
    ]);
    expect(branches().map(at)).toEqual(l.hosts.map((h) => [px(h.box.x), px(h.box.y)]));
    const height = (el: Element | null | undefined) => (el as HTMLElement).style.height;
    expect(branches().map((b) => height(b.firstElementChild))).toEqual(
      l.hosts.map((h) => px(h.box.height)),
    );
    expect(branches().map((b) => height(b.querySelector('ul > li')))).toEqual(
      l.hosts.map((h) => px(h.servers[0]?.height ?? 0)),
    );
    // Nothing to drag, nothing kept: the order comes from the data alone.
    expect(document.querySelector('[draggable="true"]')).toBeNull();
  });

  it('gives the server admin name and state, no agent version and no link (F10, D-089)', async () => {
    setLanguage('en');
    // The cache would hold no agents for him; even so no agent data shows.
    await renderPage(TopologyPage, data('server_admin'));
    const page = document.body.textContent ?? '';
    expect(page).not.toContain('host-1');
    expect(page).not.toContain('10.0.0.5');
    expect(page).not.toContain('1.2.3');
    expect(page).not.toContain('older than panel');
    const bs = branches();
    expect(bs[0].textContent).toContain('Rack <i>A</i>Agent · connected · 1 server');
    expect(bs[1].textContent).toContain('Host 1Agent · disconnected');
    expect(document.querySelector('a[href^="/admin/agents"]')).toBeNull();
    expect(
      within(hosts())
        .getAllByRole('link')
        .map((a) => a.querySelector('bdi')?.textContent),
    ).toEqual(['alpha', 'beta', 'gamma']);
  });

  it('keeps Docker host and address out of the node, also with docker_host (AGT-014)', async () => {
    setLanguage('en');
    for (const role of ['rcon_admin', 'server_admin']) {
      const { unmount } = await renderPage(TopologyPage, data(role));
      const page = document.body.textContent ?? '';
      expect(page).not.toContain('nas');
      expect(page).not.toContain('192.168.1.5');
      expect(page).not.toContain('10.0.0.9');
      expect(page).not.toContain('Connected from');
      unmount();
    }
  });

  it.each(['rcon_admin', 'server_admin'])(
    'gives the %s status with since and the load at each server like the card (FB-22)',
    async (role) => {
      setLanguage('en');
      const started = '2026-12-01T08:00:00Z';
      const one = (id: string, c: Record<string, unknown>): Server => ({
        ...(servers[0] as Server),
        id,
        name: id,
        runtime: {
          kind: 'runtime',
          server_id: id,
          container: { ...container(true), started_at: started, ...c },
        },
      });
      const list = [
        one('calm', { cpu_load: 38, mem_bytes: 5 * gb, mem_limit: 8 * gb }),
        one('busy', {
          cpu_load: 95,
          cpu_overloaded: true,
          mem_bytes: 7.5 * gb,
          mem_limit: 8 * gb,
          mem_overloaded: true,
        }),
        one('down', { state: 'exited', cpu_load: 1, mem_bytes: gb, mem_limit: 8 * gb }),
      ];
      await renderPage(TopologyPage, [
        [sessionKey, session(role)],
        [serversKey, list],
        [agentsKey, agents],
      ]);
      const node = (id: string) =>
        within(hosts()).getByRole('link', { name: id }).parentElement as HTMLElement;
      const fact = (id: string, name: 'CPU' | 'RAM') =>
        within(node(id)).getByText(name).parentElement as HTMLElement;
      const value = (id: string, name: 'CPU' | 'RAM') =>
        fact(id, name).querySelector('[data-value]')?.className;
      // Name, status in its tone, since when it runs on a line of its own
      // (D-355), load.
      const link = within(node('calm')).getByRole('link');
      expect([...link.children].map((c) => c.textContent)).toEqual([
        'calm',
        'running',
        `since ${formatDateTime(started, 'en')}`,
        'CPU38 %RAM5.0 / 8.0 GB',
      ]);
      expect(within(node('calm')).getByText('running').className).toContain('text-ok');
      expect(fact('calm', 'CPU').textContent).toBe('CPU38 %');
      expect(fact('calm', 'RAM').textContent).toBe('RAM5.0 / 8.0 GB');
      expect(fact('calm', 'CPU').querySelector('svg')).not.toBeNull();
      expect(fact('calm', 'RAM').querySelector('svg')).not.toBeNull();
      expect(value('calm', 'CPU')).not.toContain('text-warn');
      expect(fact('calm', 'CPU').querySelector('[data-bar]')).not.toBeNull();
      // A lasting overload turns the value to the warning colour (UI-030).
      expect(value('busy', 'CPU')).toContain('text-warn');
      expect(value('busy', 'RAM')).toContain('text-warn');
      // Stopped: no since, a dash for each value.
      expect(within(node('down')).getByText('stopped')).toBeTruthy();
      expect(node('down').textContent).not.toContain('since');
      expect(fact('down', 'CPU').textContent).toBe('CPU–');
      expect(fact('down', 'RAM').textContent).toBe('RAM–');
    },
  );

  it('has no since and no load at a server without container data (FB-22)', async () => {
    setLanguage('en');
    await renderPage(TopologyPage, data('rcon_admin'));
    const gamma = within(hosts()).getByRole('link', { name: 'gamma' }).parentElement as HTMLElement;
    expect(gamma.textContent).toBe('gammaoffline');
    // The empty lines keep their place.
    expect(gamma.querySelector('a')?.children).toHaveLength(4);
  });

  // UI-032: hidden values go at servers and hosts, both together with their
  // line; the server nodes stay as high as each other.
  it.each([
    [{ display_cpu: false }, 'RAM16.0 / 64.0 GB', 3, 4],
    [{ display_mem: false }, 'CPU18 %', 3, 4],
    [{ display_cpu: false, display_mem: false }, undefined, 2, 3],
  ])('leaves out hidden load values %o', async (ui, load, hostLines, serverLines) => {
    setLanguage('en');
    const s = { ...session('server_admin'), ui: { ...session('server_admin').ui, ...ui } };
    await renderPage(TopologyPage, [
      [sessionKey, s],
      [serversKey, servers],
    ]);
    const host = branches()[0].firstElementChild as HTMLElement;
    expect(host.children[3]?.textContent).toBe(load);
    expect(host.style.height).toBe(`${nodeHeight(hostLines)}px`);
    const nodes = [...hosts().querySelectorAll<HTMLElement>('li[data-status]')];
    expect(nodes.map((n) => n.style.height)).toEqual(
      nodes.map(() => `${nodeHeight(serverLines)}px`),
    );
    for (const [flag, name] of [
      ['display_cpu', 'CPU'],
      ['display_mem', 'RAM'],
    ] as const)
      if (flag in ui) expect(document.body.textContent).not.toContain(name);
  });

  it('zooms on a phone, a server leads to its console, a host nowhere (UI-012)', async () => {
    vi.stubGlobal('matchMedia', () => ({
      matches: true,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    }));
    setLanguage('en');
    await renderPage(TopologyPage, data('rcon_admin'));
    const zoom = () => Number(screen.getByTestId('picture').style.zoom);
    expect(zoom()).toBe(1);
    fireEvent.click(screen.getByRole('button', { name: 'Zoom out' }));
    const small = zoom();
    expect(small).toBeLessThan(1);
    fireEvent.click(screen.getByRole('button', { name: 'Zoom in' }));
    fireEvent.click(screen.getByRole('button', { name: 'Zoom in' }));
    expect(zoom()).toBeGreaterThan(1);
    const alpha = within(hosts()).getByRole('link', { name: 'alpha' });
    expect(alpha.getAttribute('href')).toBe('/consoles/s1');
    // The page of the agents is on the desktop only.
    expect(agentLink('a1')).toBeNull();
    expect(hosts().textContent).toContain('Agent 1.2.3');
  });

  it('has no text outside the language files (NFR-007)', async () => {
    setLanguage('xx');
    const { container: el } = await renderPage(TopologyPage, data('rcon_admin'));
    const names = /^(title=)?(Rack <i>A<\/i>|1\.2\.3|1\.1\.0|alpha|beta|gamma)$/;
    expect(unmarked(el).filter((s) => !names.test(s.trim()))).toEqual([]);
  });
});
