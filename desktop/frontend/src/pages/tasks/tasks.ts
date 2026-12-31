import type { TASKS } from "@/layout/nav";
import type { Tone } from "@/layout/theme";
import type { BulkHostState, BulkTask, BulkTaskHost, BulkTaskKind } from "@/lib/api";
import type { ScopeChange } from "@/lib/api/agents/plugins";
import { isOnePlace, onePlaceSentence, onePlaceTitle, onePlaceUnknown } from "./onePlace";
import { isRemovalKind, removalTitle, removedSentence } from "./removed";
import { fileGone, fileSentence, fileTitle, isFileKind } from "./sentFile";
import { isKeyKind, keySentence } from "./sshKeys";
import { FIX_CODES, type FixOutcome, fixOutcome, isFix, isPackageKind, packageSentence, packageTaskTitle } from "./packageUpdates";
import { explainBulkInstallRow } from "@/pages/host/plugins/installErrors";
import { waitsForPlace } from "@/lib/queries/bulkTasks";
import { t, word } from "@/i18n";

import { connectionSentence } from "./connection";

export { hostsDone } from "@/lib/queries/bulkTasks";

// What a bulk task and its hosts are called, and what can be done about
// them (#533). The words follow "Tasks" in docs/hosts.md.

interface StateLook {
    label: string;
    tone: Tone;
}

/** What became of a host, as shown: its state, except that a host
 *  that waits for an approval, which the server keeps as failed with a
 *  code, did not fail. An update for a vulnerability has outcomes of its own. */
export type HostOutcome = BulkHostState | "needs_approval" | FixOutcome;

// HOST_OUTCOMES are the outcomes of a host, in the order they are shown.
// Unknown is amber: nobody knows, so it is neither a success nor a
// failure. So is what waits for a person. Grey is what nothing was sent to.
export const HOST_OUTCOMES: Record<HostOutcome, { tone: Tone }> = {
    succeeded: { tone: "success" },
    updatable: { tone: "success" },
    repaired: { tone: "success" },
    needs_restart: { tone: "warning" },
    needs_service_restart: { tone: "warning" },
    still_there: { tone: "warning" },
    not_known: { tone: "warning" },
    cannot_update: { tone: "warning" },
    failed: { tone: "danger" },
    needs_approval: { tone: "warning" },
    unknown: { tone: "warning" },
    offline: { tone: "neutral" },
    cancelled: { tone: "neutral" },
    running: { tone: "info" },
    queued: { tone: "neutral" },
};

export const outcomeLabel = (outcome: HostOutcome) => t(`tasks:outcome.${outcome}`);

export function hostOutcome(h: BulkTaskHost): HostOutcome {
    return h.code === "needs_approval" ? h.code : (fixOutcome(h) ?? h.state);
}

/** How many hosts have an outcome. */
export function outcomeCount(task: BulkTask, outcome: HostOutcome): number {
    const { state, codes, others } = asState(outcome, isFix(task));
    const n = codes.reduce((sum, code) => sum + (task.codes?.[code] ?? 0), 0);
    return others ? (task.counts[state] ?? 0) - n : n;
}

export interface OutcomeCount extends StateLook {
    outcome: HostOutcome;
    count: number;
}

/** The outcomes that have hosts, and how many. */
export function outcomeCounts(task: BulkTask): OutcomeCount[] {
    return (Object.keys(HOST_OUTCOMES) as HostOutcome[]).flatMap((outcome) => {
        const count = outcomeCount(task, outcome);
        return count > 0 ? [{ outcome, count, label: outcomeLabel(outcome), ...HOST_OUTCOMES[outcome] }] : [];
    });
}

/** The state that the server has for an outcome, and the codes that such a host has, or that it has none of. */
function asState(outcome: HostOutcome, fix: boolean): { state: BulkHostState; codes: readonly string[]; others?: boolean } {
    if (outcome === "needs_approval") return { state: "failed", codes: ["needs_approval"] };
    if (outcome === "cannot_update") return { state: "failed", codes: fix ? FIX_CODES.cannot : [] };
    if (outcome === "failed") return { state: "failed", codes: ["needs_approval", ...(fix ? FIX_CODES.cannot : [])], others: true };
    if (outcome === "succeeded") return { state: "succeeded", codes: fix ? FIX_CODES.done : [], others: true };
    const code = FIX_CODES.done.find((c) => c === outcome);
    if (code) return { state: "succeeded", codes: fix ? [code] : [] };
    return { state: outcome as BulkHostState, codes: [], others: true };
}

/** The states the server takes for outcomes of a task, to filter hosts or to retry. */
export function outcomeStates(outcomes: readonly string[], task?: BulkTask): string[] {
    return outcomes.map((o) => {
        if (!(o in HOST_OUTCOMES)) return o;
        const { state, codes, others } = asState(o as HostOutcome, !!task && isFix(task));
        return codes.length ? `${state}:${others ? "!" : ""}${codes.join("|")}` : state;
    });
}

/** How the whole task is doing. */
export function taskState(task: BulkTask): StateLook {
    if (waitsForPlace(task)) return { label: outcomeLabel("queued"), tone: HOST_OUTCOMES.queued.tone };
    if (task.state === "running") return { label: task.cancelled_at_ms ? t("tasks:state.stopping") : t("tasks:state.running"), tone: "info" };
    const label = task.cancelled_at_ms ? t("tasks:state.cancelled") : t("tasks:state.finished");
    if (outcomeCount(task, "failed") > 0) return { label, tone: "danger" };
    if (outcomeCounts(task).some((c) => c.tone === "warning")) return { label, tone: "warning" };
    return { label, tone: task.counts.succeeded === task.hosts ? "success" : "neutral" };
}

export const kindLabel = (kind: BulkTaskKind) => t(`tasks:kind.${kind}`);

// What it takes to start a task of a kind, and to see one.
export const TASK_NEEDS: Record<BulkTaskKind, (typeof TASKS)[number]> = {
    exec: "hosts:exec",
    connect_check: "hosts:exec",
    agent_upgrade: "hosts:upgrade",
    plugin_install: "plugins:manage",
    plugin_upgrade: "plugins:manage",
    package_check: "hosts:exec",
    package_install: "hosts:exec",
    ssh_key_add: "hosts:exec",
    ssh_key_remove: "hosts:exec",
    ssh_key_restore: "hosts:exec",
    file_send: "files:write",
    file_restore: "files:write",
    file_delete: "files:delete",
    file_trash: "files:write",
    host_report: "hosts:read",
    security_scan: "hosts:scan",
    config_audit: "hosts:scan",
    inventory_read: "inventory:refresh",
    service_action: "hosts:exec",
    container_action: "hosts:exec",
};

/** Whether its title is a line that was typed, and not the name of a script. */
export const isCommand = (task: BulkTask) => task.kind === "exec" && !task.script_id;

/** What the task does; for a command, the line that was typed. */
export function taskTitle(task: BulkTask): string {
    switch (task.kind) {
        case "exec":
            return task.title.replace(/^sh -c /, "") || t("tasks:title.unreadable");
        case "connect_check":
            return t("tasks:title.connectCheck", { target: task.title });
        case "agent_upgrade":
            return t("tasks:title.agentUpgrade", { version: task.title });
        case "plugin_install":
            return t("tasks:title.pluginInstall", { plugin: task.title });
        case "ssh_key_add":
        case "ssh_key_remove":
        case "ssh_key_restore":
            return t(`tasks:title.${task.kind}`, { keys: task.title });
        case "file_send":
        case "file_restore":
            return fileTitle(task.kind, task.title);
        case "file_delete":
        case "file_trash":
            return removalTitle(task.kind, task.title);
        case "host_report":
            return t("tasks:title.host_report");
        default:
            return otherTitle(task);
    }
}

function otherTitle(task: BulkTask): string {
    if (isPackageKind(task.kind)) return packageTaskTitle(task);
    if (isOnePlace(task.kind)) return onePlaceTitle(task.kind, task.title);
    return t("tasks:title.pluginUpgrade", { plugin: task.title });
}

/** Why nobody knows how it ended, and what that means. */
export function unknownMeaning(kind: BulkTaskKind): string {
    if (kind === "connect_check") return t("tasks:unknown.checkHarmless");
    if (kind === "host_report") return t("tasks:unknown.report");
    if (isPackageKind(kind)) return t("tasks:updates.unknown");
    if (isKeyKind(kind)) return t("tasks:keys.unknown");
    if (isFileKind(kind)) return t("tasks:file.unknown");
    if (isRemovalKind(kind)) return t("tasks:removed.unknown");
    if (isOnePlace(kind)) return onePlaceUnknown(kind);
    return kind === "exec" ? t("tasks:unknown.command") : t("tasks:unknown.other");
}

// codeMeaning says what a code means where the server's own text does not say
// enough to a person.
const codeMeaning = (code: string) => word("tasks:code", code, "");

/** Why a task that ended did not do its one host. */
export function whyNot(task: BulkTask): string {
    const [code = ""] = Object.keys(task.codes ?? {});
    return task.counts.unknown ? hostSentence(task.kind, { state: "unknown", code } as BulkTaskHost) : codeMeaning(code);
}

/** The code of a host that is look only: it was left out, or its agent refused it. */
export const LOOK_ONLY = "host_look_only";

/** What became of a host, in a sentence; empty when its state says it all. */
export function hostSentence(kind: BulkTaskKind, h: BulkTaskHost): string {
    if (h.code === LOOK_ONLY) return codeMeaning(h.code);
    switch (h.state) {
        case "queued":
            return onePlaceSentence(kind, h);
        case "running":
            return h.upgrade ? upgradePhase(h.upgrade) : removedSentence(kind, h) || packageSentence(kind, h) || onePlaceSentence(kind, h);
        case "offline":
            return t("tasks:offline");
        case "unknown":
            return [
                h.code === "server_stopped" ? t("tasks:unknown.serverStopped") : h.code === "still_working" ? t("tasks:unknown.stillWorking") : t("tasks:unknown.connectionBroke"),
                removedSentence(kind, h),
                unknownMeaning(kind),
            ].filter(Boolean).join(t("common:space"));
        case "cancelled":
            return removedSentence(kind, h) || outcome(h);
        default:
            return endSentence(kind, h);
    }
}

function endSentence(kind: BulkTaskKind, h: BulkTaskHost): string {
    if (kind === "host_report" && h.state === "succeeded") return t("tasks:reportReady");
    if (isPackageKind(kind)) return packageSentence(kind, h) || answer(h);
    if (isKeyKind(kind)) return keySentence(kind, h);
    if (isOnePlace(kind)) return onePlaceSentence(kind, h);
    return isFileKind(kind) ? fileSentence(h) : removedSentence(kind, h) || outcome(h);
}

const outcome = (h: BulkTaskHost) => (h.code && codeMeaning(h.code)) || answer(h);

/** What the agent answered, or the server says about it. */
function answer(h: BulkTaskHost): string {
    if (h.connection) return connectionSentence(h.connection, h.code);
    if (h.plugin) return explainBulkInstallRow(h.plugin) || installedFrom(h.plugin.from_version);
    if (h.state === "succeeded" && h.upgrade) {
        return h.upgrade.resolved_version
            ? t("tasks:installedVersion", { version: h.upgrade.resolved_version })
            : t("tasks:installedBuild");
    }
    if (h.exit_code !== undefined) return h.exit_code === 0 ? "" : t("tasks:exitCode", { code: h.exit_code });
    return h.error ?? "";
}

function installedFrom(version?: string): string {
    return version ? t("tasks:installedOver", { version }) : "";
}

/** How much of the running hosts is done, 0 to 1, as far as they say. */
export function runningPart(hosts: readonly BulkTaskHost[]): number {
    const running = hosts.filter((h) => h.state === "running");
    const parts = running.map(({ upgrade: u, removed: r, job }) => {
        if (u?.bytes_total) return (u.bytes_done ?? 0) / u.bytes_total;
        if (job?.total) return job.done / job.total;
        return r?.total ? (r.done + r.left) / r.total : 0;
    });
    return parts.reduce((sum, p) => sum + Math.min(p, 1), 0) / (running.length || 1);
}

function upgradePhase(u: NonNullable<BulkTaskHost["upgrade"]>): string {
    const phase = u.phase.replace(/^PHASE_/, "").toLowerCase().replace(/_/g, " ");
    const words = word("tasks:phase", phase, phase.charAt(0).toUpperCase() + phase.slice(1));
    return u.bytes_total
        ? t("tasks:phaseDone", { phase: words, percent: Math.round(((u.bytes_done ?? 0) / u.bytes_total) * 100) })
        : words;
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

/** Whether hosts wait for someone to approve what they were asked. */
export function waitsForApproval(task: BulkTask): boolean {
    return task.state === "finished" && outcomeCount(task, "needs_approval") > 0;
}

/**
 * retryChoices are the outcomes a finished task can be repeated for. What
 * may have run already is offered, but never ticked for the user. Hosts
 * that wait for an approval are repeated by giving it.
 */
export function retryChoices(task: BulkTask): RetryChoice[] {
    if (!task.can_retry) return [];
    const all: Omit<RetryChoice, "count">[] = [
        { outcome: "failed", label: t("tasks:retry.failed"), ticked: true },
        { outcome: "cannot_update", label: t("tasks:retry.cannotUpdate"), ticked: true },
        { outcome: "offline", label: t("tasks:retry.offline"), ticked: true },
        { outcome: "cancelled", label: t("tasks:retry.cancelled"), ticked: false },
        {
            outcome: "unknown",
            label: t("tasks:retry.unknown"),
            ticked: harmless(task.kind),
            warning: retryWarning(task.kind),
        },
    ];
    // There is nothing to choose on a single host.
    return all.map((c) => ({ ...c, ticked: c.ticked || (!!task.hostname && !c.warning), count: outcomeCount(task, c.outcome) })).filter((c) => c.count > 0);
}

/** Whether doing it once more does no harm. */
export const harmless = (kind: BulkTaskKind) => kind === "connect_check" || kind === "host_report" || isOnePlace(kind) || isKeyKind(kind) || isFileKind(kind);

function retryWarning(kind: BulkTaskKind): string | undefined {
    if (harmless(kind) || isPackageKind(kind)) return undefined;
    return kind === "exec" ? t("tasks:retry.unknownCommand") : t("tasks:retry.unknownOther");
}

/** Why the task cannot be repeated although hosts are left, if so. */
export function noRetryReason(task: BulkTask): string | undefined {
    const names = task.request?.env_names;
    if (names?.length) {
        return t("tasks:retry.environment", { names: names.join(", ") });
    }
    return fileGone(task) ? t("tasks:file.gone") : undefined;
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
