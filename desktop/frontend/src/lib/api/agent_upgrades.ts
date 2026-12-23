// Agent upgrades of a project (internal/api/handler_fleet_upgrades_v1.go). The summary has
// the hosts whose agent is too old for a plugin or older than the current release. A bulk
// upgrade is a bulk task (bulk.ts).

import { authJSON } from "../auth";
import { postJSON } from "./bulk";
import type * as api from "./schema.gen";

export type HeldBackPlugin = api.HeldBackPlugin;

export type AgentUpgradeHost = api.UpgradeSummaryHost;

export type AgentUpgradeSummary = api.UpgradeSummary;

export type BulkAgentUpgradeRequest = api.StartUpgradeBatchRequest;

const base = (pid: string) =>
    `/api/v1/projects/${encodeURIComponent(pid)}/agent_upgrades`;

export async function getAgentUpgradeSummary(pid: string): Promise<AgentUpgradeSummary> {
    const r = await authJSON<AgentUpgradeSummary>(`${base(pid)}/summary`);
    return {
        ...r,
        held_back_plugins: r.held_back_plugins ?? [],
        hosts: (r.hosts ?? []).map((h) => ({ ...h, blocks: h.blocks ?? [] })),
    };
}

/** Starts a bulk upgrade, a bulk task; answers with the task's id.
 *  Project admin only. */
export function startBulkAgentUpgrade(pid: string, body: BulkAgentUpgradeRequest): Promise<{ id: string }> {
    return postJSON(base(pid), body);
}
