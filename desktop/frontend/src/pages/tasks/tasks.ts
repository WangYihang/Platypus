import type { TASKS } from "@/layout/nav";
import type { Tone } from "@/layout/theme";
import type { BulkHostState, BulkTask, BulkTaskHost, BulkTaskKind } from "@/lib/api";
import type { ScopeChange } from "@/lib/api/agents/plugins";
import { explainBulkInstallRow } from "@/pages/host/plugins/installErrors";

// What a bulk task and its hosts are called, and what can be done about
// them (#533). The words follow "Bulk tasks" in docs/hosts.md.

interface StateLook {
    label: string;
    /** The label for several hosts, where it differs. */
    many?: string;
    tone: Tone;
}

/** What became of a host, as shown: its state, except that a host whose
 *  scope change waits for an approval, which the server keeps as failed
 *  with a code, did not fail. */
export type HostOutcome = BulkHostState | "needs_approval";

// HOST_OUTCOMES are the outcomes of a host, in the order they are shown.
// Unknown is amber: nobody knows, so it is neither a success nor a
// failure. So is what waits for a person. Grey is what nothing was sent to.
export const HOST_OUTCOMES: Record<HostOutcome, StateLook> = {
    succeeded: { label: "Succeeded", tone: "success" },
    failed: { label: "Failed", tone: "danger" },
    needs_approval: { label: "Needs approval", many: "Need approval", tone: "warning" },
    unknown: { label: "Unknown", tone: "warning" },
    offline: { label: "Offline", tone: "neutral" },
    cancelled: { label: "Cancelled", tone: "neutral" },
    running: { label: "Running", tone: "info" },
    queued: { label: "Waiting", tone: "neutral" },
};

export function hostOutcome(h: BulkTaskHost): HostOutcome {
    return h.code === "needs_approval" ? h.code : h.state;
}

/** How many hosts have an outcome. */
export function outcomeCount(t: BulkTask, outcome: HostOutcome): number {
    const waiting = t.codes?.needs_approval ?? 0;
    if (outcome === "needs_approval") return waiting;
    return (t.counts[outcome] ?? 0) - (outcome === "failed" ? waiting : 0);
}

export interface OutcomeCount extends StateLook {
    outcome: HostOutcome;
    count: number;
}

/** The outcomes that have hosts, and how many. */
export function outcomeCounts(t: BulkTask): OutcomeCount[] {
    return (Object.keys(HOST_OUTCOMES) as HostOutcome[]).flatMap((outcome) => {
        const count = outcomeCount(t, outcome);
        return count > 0 ? [{ outcome, count, ...HOST_OUTCOMES[outcome] }] : [];
    });
}

/** The states the server takes for outcomes, to filter hosts or to retry. */
export function outcomeStates(outcomes: readonly string[]): string[] {
    const states: Record<string, string> = { failed: "failed:!needs_approval", needs_approval: "failed:needs_approval" };
    return outcomes.map((o) => states[o] ?? o);
}

/** How many hosts are done. */
export function hostsDone(t: BulkTask): number {
    return t.hosts - (t.counts.queued ?? 0) - (t.counts.running ?? 0);
}

/** How the whole task is doing. */
export function taskState(t: BulkTask): StateLook {
    if (t.state === "running") return { label: t.cancelled_at_ms ? "Stopping" : "Running", tone: "info" };
    const label = t.cancelled_at_ms ? "Cancelled" : "Finished";
    if (outcomeCount(t, "failed") > 0) return { label, tone: "danger" };
    if (t.counts.unknown || outcomeCount(t, "needs_approval") > 0) return { label, tone: "warning" };
    return { label, tone: t.counts.succeeded === t.hosts ? "success" : "neutral" };
}

export const TASK_KINDS: Record<BulkTaskKind, string> = {
    exec: "Command",
    agent_upgrade: "Agent upgrade",
    plugin_install: "Plugin install",
    plugin_upgrade: "Plugin upgrade",
};

// What it takes to start a task of a kind, and to see one.
export const TASK_NEEDS: Record<BulkTaskKind, (typeof TASKS)[number]> = {
    exec: "hosts:exec",
    agent_upgrade: "hosts:upgrade",
    plugin_install: "plugins:manage",
    plugin_upgrade: "plugins:manage",
};

/** What the task does; for a command, the line that was typed. */
export function taskTitle(t: BulkTask): string {
    switch (t.kind) {
        case "exec":
            return t.title.replace(/^sh -c /, "") || "A command this server cannot read";
        case "agent_upgrade":
            return `Upgrade agents to ${t.title}`;
        case "plugin_install":
            return `Install ${t.title}`;
        default:
            return `Upgrade to ${t.title}`;
    }
}

/** Why nobody knows how it ended, and what that means. */
export function unknownMeaning(kind: BulkTaskKind): string {
    return kind === "exec" ? "The command may have run." : "It may have taken effect, or may still finish.";
}

// CODES says what a code means where the server's own text does not say
// enough to a person.
const CODES: Record<string, string> = {
    not_sent: "It could not be sent, so nothing ran.",
    request_unreadable: "The server can no longer read what was asked for. Nothing was sent; start it again.",
    busy: "Another task was already upgrading this agent.",
    forbidden: "Not started: whoever started the task may no longer do this here.",
    cancelled: "Cancelled before it started.",
    caller_disconnected: "Not started: the API call that asked for it was closed.",
    host_not_in_project: "Not started: the host had left the project.",
    host_archived: "Not started: the host was archived.",
    host_rejected: "Not started: the host was rejected.",
    plugin_not_installed: "The plugin is not installed on this host.",
};

/** What became of a host, in a sentence; empty when its state says it all. */
export function hostSentence(kind: BulkTaskKind, h: BulkTaskHost): string {
    switch (h.state) {
        case "queued":
            return "";
        case "running":
            return h.upgrade ? upgradePhase(h.upgrade) : "";
        case "offline":
            return "The agent was not connected. Nothing was sent.";
        case "unknown":
            return `${h.code === "server_stopped" ? "The server stopped meanwhile." : "The connection broke before the answer."} ${unknownMeaning(kind)}`;
        default:
            return (h.code && CODES[h.code]) || answer(h);
    }
}

/** What the agent answered, or the server says about it. */
function answer(h: BulkTaskHost): string {
    if (h.plugin) return explainBulkInstallRow(h.plugin) || installedFrom(h.plugin.from_version);
    if (h.state === "succeeded" && h.upgrade) {
        return `Installed ${h.upgrade.resolved_version || "the new build"}. The agent restarts with it.`;
    }
    if (h.exit_code !== undefined) return h.exit_code === 0 ? "" : `It ended with exit code ${h.exit_code}.`;
    return h.error ?? "";
}

function installedFrom(version?: string): string {
    return version ? `Installed over ${version}.` : "";
}

function upgradePhase(u: NonNullable<BulkTaskHost["upgrade"]>): string {
    const phase = u.phase.replace(/^PHASE_/, "").toLowerCase().replace(/_/g, " ");
    const words = phase.charAt(0).toUpperCase() + phase.slice(1);
    return u.bytes_total ? `${words}, ${Math.round(((u.bytes_done ?? 0) / u.bytes_total) * 100)}%` : words;
}

export interface RetryChoice {
    outcome: HostOutcome;
    count: number;
    label: string;
    /** Ticked when the dialog opens. */
    ticked: boolean;
    /** What to think of before ticking it. */
    warning?: string;
}

/** Whether hosts wait for someone to approve a scope change. */
export function waitsForApproval(t: BulkTask): boolean {
    return t.state === "finished" && outcomeCount(t, "needs_approval") > 0;
}

/**
 * retryChoices are the outcomes a finished task can be repeated for. What
 * may have run already is offered, but never ticked for the user. Hosts
 * that wait for an approval are repeated by giving it.
 */
export function retryChoices(t: BulkTask): RetryChoice[] {
    if (t.state !== "finished") return [];
    const all: Omit<RetryChoice, "count">[] = [
        { outcome: "failed", label: "that failed", ticked: true },
        { outcome: "offline", label: "that were offline", ticked: true },
        { outcome: "cancelled", label: "that were cancelled", ticked: false },
        {
            outcome: "unknown",
            label: "with an unknown outcome",
            ticked: false,
            warning:
                t.kind === "exec"
                    ? "The command may have run there already. A retry can run it a second time."
                    : "It may have taken effect there already, or may still be under way.",
        },
    ];
    return all.map((c) => ({ ...c, count: outcomeCount(t, c.outcome) })).filter((c) => c.count > 0);
}

/** Why the task cannot be repeated although hosts are left, if so. */
export function noRetryReason(t: BulkTask): string | undefined {
    const names = t.request?.env_names;
    if (names?.length) {
        return `This command had environment values (${names.join(", ")}), which are not kept. To repeat it, send it again.`;
    }
    return undefined;
}

/** Hosts whose scope change needs one approval: they share its digest
 *  (#475). */
export interface ApprovalGroup {
    change: ScopeChange;
    hosts: BulkTaskHost[];
}

/** The hosts that wait for an approval, grouped by the digest of their
 *  change, in the order they came. */
export function approvalGroups(hosts: readonly BulkTaskHost[]): ApprovalGroup[] {
    const groups = new Map<string, ApprovalGroup>();
    for (const h of hosts) {
        const change = h.plugin?.scope_change;
        if (hostOutcome(h) !== "needs_approval" || !change) continue;
        const g = groups.get(change.digest) ?? { change, hosts: [] };
        g.hosts.push(h);
        groups.set(change.digest, g);
    }
    return [...groups.values()];
}

/** Decodes a base64 []byte from the server as UTF-8 text. */
export function decodeOutput(b64: string | undefined): string {
    if (!b64) return "";
    return new TextDecoder().decode(Uint8Array.from(atob(b64), (ch) => ch.charCodeAt(0)));
}
