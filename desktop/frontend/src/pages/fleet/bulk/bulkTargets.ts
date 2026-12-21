import type { BulkExecResult, Host } from "@/lib/api";
import type { BulkInstallRow, ScopeChange } from "@/lib/api/agents/plugins";

// Pure helpers for bulk actions on a tag-filtered host list (#502).
// A bulk action goes to the agent ids previewed when its dialog
// opened; the tag filters only describe that choice (the selector the
// server records in the activity log).

/** The agent ids of hosts, in order: hosts without an agent are dropped, repeats kept once. */
export function targetsFromHosts(hosts: readonly Host[]): string[] {
    const seen = new Set<string>();
    const out: string[] = [];
    for (const h of hosts) {
        const id = h.agent_id;
        if (!id || seen.has(id)) continue;
        seen.add(id);
        out.push(id);
    }
    return out;
}

/** The selector for the active tag filters: "tag:env=prod,tag:role=db". */
export function selectorLabel(tags: readonly string[]): string {
    return tags.map((t) => `tag:${t}`).join(",");
}

export type ExecOutcome = "succeeded" | "command_failed" | "failed" | "offline";

/**
 * How one host's bulk exec went: succeeded (exit 0), command_failed
 * (ran, non-zero exit), failed (did not run or no usable reply) or
 * offline (agent not connected).
 */
export function classifyExecRow(row: BulkExecResult): ExecOutcome {
    if (row.error?.startsWith("agent_offline:")) return "offline";
    if (!row.ok || row.error) return "failed";
    return (row.exit_code ?? 0) === 0 ? "succeeded" : "command_failed";
}

export type ExecCounts = Record<ExecOutcome, number>;

export function countExecOutcomes(rows: readonly BulkExecResult[]): ExecCounts {
    const c: ExecCounts = { succeeded: 0, command_failed: 0, failed: 0, offline: 0 };
    for (const r of rows) c[classifyExecRow(r)]++;
    return c;
}

/** Decodes a base64 []byte from the server as UTF-8 text. */
export function decodeOutput(b64: string | undefined): string {
    if (!b64) return "";
    try {
        const bin = atob(b64);
        const bytes = Uint8Array.from(bin, (ch) => ch.charCodeAt(0));
        return new TextDecoder().decode(bytes);
    } catch {
        return b64;
    }
}

/**
 * Splits a command line into the exec request's command and args: as
 * `sh -c <line>` with a shell, else on whitespace (no quoting).
 */
export function commandFromLine(line: string, shell: boolean): { command: string; args: string[] } {
    const trimmed = line.trim();
    if (shell) return { command: "sh", args: ["-c", trimmed] };
    const [command = "", ...args] = trimmed.split(/\s+/).filter(Boolean);
    return { command, args };
}

/** A host's display name. */
export function hostLabel(h: Host): string {
    return h.primary_alias || h.hostname || h.machine_id?.slice(0, 8) || h.id;
}

export type InstallOutcome = BulkInstallRow["status"];

export type InstallCounts = Record<InstallOutcome, number>;

/** How many hosts of a bulk plugin install (#508) ended each way. */
export function countInstallOutcomes(rows: readonly BulkInstallRow[]): InstallCounts {
    const c: InstallCounts = {
        installed: 0,
        failed: 0,
        incompatible: 0,
        offline: 0,
        in_progress: 0,
        needs_approval: 0,
        up_to_date: 0,
    };
    for (const r of rows) c[r.status]++;
    return c;
}

/** A bulk install row's status in words: an incompatible host says
 *  whether an agent upgrade would help. */
export function installStatusLabel(row: BulkInstallRow): string {
    switch (row.status) {
        case "incompatible":
            return row.code === "needs_agent_upgrade" ? "needs agent upgrade" : "unsupported";
        case "in_progress":
            return "outcome unknown";
        case "needs_approval":
            return "needs approval";
        case "up_to_date":
            return "up to date";
        default:
            return row.status;
    }
}

/** Hosts of a bulk install or upgrade whose scope change needs one
 *  approval: they share the change's digest (#475). */
export interface ApprovalGroup {
    change: ScopeChange;
    agentIDs: string[];
}

/** The needs_approval rows grouped by the digest of their change, in
 *  the order the rows came. */
export function approvalGroups(rows: readonly BulkInstallRow[]): ApprovalGroup[] {
    const groups = new Map<string, ApprovalGroup>();
    for (const r of rows) {
        const ch = r.scope_change;
        if (r.status !== "needs_approval" || !ch) continue;
        const g = groups.get(ch.digest) ?? { change: ch, agentIDs: [] };
        g.agentIDs.push(r.agent_id);
        groups.set(ch.digest, g);
    }
    return [...groups.values()];
}

/** prev with each agent's row replaced by its row in next, if any. */
export function mergeBulkRows(prev: readonly BulkInstallRow[], next: readonly BulkInstallRow[]): BulkInstallRow[] {
    const byAgent = new Map(next.map((r) => [r.agent_id, r]));
    return prev.map((r) => byAgent.get(r.agent_id) ?? r);
}
