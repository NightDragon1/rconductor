// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Server } from '@/api/servers';
import { cardStatus, summaryOf } from '@/lib/status';

export type HostCounts = { running: number; stopped: number; error: number };

// hostCounts sums the card status of the servers into running, stopped
// and error (UI-021) as summaryOf assigns them.
export function hostCounts(servers: Server[]): HostCounts {
  const out = { running: 0, stopped: 0, error: 0 };
  for (const s of servers) {
    out[summaryOf(cardStatus(s))]++;
  }
  return out;
}

export type AgentHost = {
  agentId: string;
  // displayName is foreign data (SEC-006); undefined shows a placeholder.
  displayName?: string;
  servers: Server[];
};

// byAgent sorts the servers by their agent for the topology (UI-010): the
// display name of the host comes from the agent, if the role may read it,
// else from the host group of its servers (D-089). names holds the agents
// the role may read; one without a server is a host too (AGT-018). Named
// hosts first by name, the others after them in the order of the answer;
// servers without an agent come apart as the rest.
export function byAgent(
  servers: Server[],
  names: Map<string, string | undefined> = new Map(),
  lng = 'en',
): { hosts: AgentHost[]; rest: Server[] } {
  const groups = new Map<string, AgentHost>();
  const rest: Server[] = [];
  const group = (agentId: string) => {
    let g = groups.get(agentId);
    if (!g) {
      g = { agentId, displayName: names.get(agentId), servers: [] };
      groups.set(agentId, g);
    }
    return g;
  };
  for (const s of servers) {
    if (!s.agent_id) {
      rest.push(s);
      continue;
    }
    const g = group(s.agent_id);
    g.displayName ??= s.host_group?.display_name;
    g.servers.push(s);
  }
  for (const id of names.keys()) group(id);
  const hosts = [...groups.values()];
  const named = hosts.filter((g) => g.displayName);
  named.sort((a, b) => (a.displayName ?? '').localeCompare(b.displayName ?? '', lng));
  return { hosts: [...named, ...hosts.filter((g) => !g.displayName)], rest };
}
