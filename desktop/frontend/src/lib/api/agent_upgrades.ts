// Project-level agent upgrades (#408). Mirrors the shapes in
// internal/api/handler_fleet_upgrades_v1.go.
//
// The summary lists the hosts that need an agent upgrade: those the
// server holds plugin versions back from because their agent is too
// old (#406), and those whose build trails the distributor's current
// one. A bulk upgrade runs the single-host upgrade on many agents in
// the background, a few at a time; poll the batch for progress.

import { authJSON } from "../auth";
import type { PluginInstallBlock } from "./agents/plugins";

export interface HeldBackPlugin {
    plugin_id: string;
    /** The version held back (not the one installed). */
    version: string;
    /** Number of hosts it is held back on. */
    hosts: number;
    reasons: string[];
}

export interface AgentUpgradeHost {
    host_id: string;
    agent_id: string;
    hostname: string;
    online: boolean;
    build_version: string;
    /** The agent never advertised what it can run (built before #406). */
    legacy_agent: boolean;
    /** Older than latest_agent_version. */
    outdated: boolean;
    /** At least one plugin version waits for an agent upgrade. */
    held_back: boolean;
    blocks: PluginInstallBlock[];
}

export interface AgentUpgradeSummary {
    /** "" when the distributor publishes no agent build. */
    latest_agent_version: string;
    affected_hosts: number;
    online_affected_hosts: number;
    held_back_hosts: number;
    outdated_hosts: number;
    /** Distinct plugins held back on at least one host. */
    held_back_plugin_count: number;
    held_back_plugins: HeldBackPlugin[];
    /** Affected hosts only. */
    hosts: AgentUpgradeHost[];
}

export type AgentUpgradeItemState =
    | "queued"
    | "running"
    | "exited"
    | "failed"
    | "in_progress"
    | "skipped_offline"
    | "skipped_busy"
    | "error";

export interface AgentUpgradeBatchItem {
    agent_id: string;
    host_id: string;
    hostname: string;
    state: AgentUpgradeItemState;
    phase?: string;
    resolved_version?: string;
    error_code?: string;
    error_message?: string;
    bytes_done?: number;
    bytes_total?: number;
    started_at_ms?: number;
    finished_at_ms?: number;
}

export interface AgentUpgradeBatch {
    id: string;
    project_id: string;
    target_version: string;
    channel: string;
    max_concurrency: number;
    created_at_ms: number;
    finished_at_ms?: number;
    done: boolean;
    items: AgentUpgradeBatchItem[];
}

export interface BulkAgentUpgradeRequest {
    agent_ids?: string[];
    all_affected?: boolean;
    target_version?: string;
    channel?: string;
    /** How the agents were chosen (e.g. "tag:env=prod"); activity log only. */
    selector?: string;
}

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

/** Starts a bulk upgrade. Project admin only. */
export async function startBulkAgentUpgrade(
    pid: string,
    body: BulkAgentUpgradeRequest,
): Promise<AgentUpgradeBatch> {
    return authJSON<AgentUpgradeBatch>(base(pid), {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
    });
}

export async function getAgentUpgradeBatch(
    pid: string,
    batchID: string,
): Promise<AgentUpgradeBatch> {
    return authJSON<AgentUpgradeBatch>(`${base(pid)}/${encodeURIComponent(batchID)}`);
}
