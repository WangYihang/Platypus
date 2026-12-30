import { describe, expect, it } from "vitest";

import type { BulkHostState, BulkTask, BulkTaskHost } from "@/lib/api";
import type { ScopeChange } from "@/lib/api/agents/plugins";

import {
    HOST_OUTCOMES,
    approvalGroups,
    decodeOutput,
    hostOutcome,
    hostSentence,
    hostsDone,
    noRetryReason,
    outcomeCounts,
    outcomeStates,
    retryChoices,
    runningPart,
    taskState,
    taskTitle,
    waitsForApproval,
} from "./tasks";

const task = (counts: BulkTask["counts"], over: Partial<BulkTask> = {}): BulkTask => ({
    id: "t1",
    project_id: "p1",
    kind: "exec",
    title: "sh -c uptime",
    state: "finished",
    can_retry: true,
    hosts: Object.values(counts).reduce((n, c) => n + c, 0),
    counts,
    max_concurrency: 8,
    created_by: "u1",
    created_at_ms: 1,
    ...over,
});
const host = (state: BulkHostState, over: Partial<BulkTaskHost> = {}): BulkTaskHost => ({
    seq: 0,
    host_id: "h",
    agent_id: "a",
    hostname: "alpha",
    state,
    ...over,
});

describe("the outcome of a host", () => {
    it("is red only when it failed, and unknown is neither red nor green", () => {
        const tones = Object.fromEntries(Object.entries(HOST_OUTCOMES).map(([s, l]) => [s, l.tone]));
        expect(tones).toEqual({
            succeeded: "success",
            failed: "danger",
            updatable: "success",
            repaired: "success",
            needs_approval: "warning",
            needs_restart: "warning",
            needs_service_restart: "warning",
            still_there: "warning",
            not_known: "warning",
            cannot_update: "warning",
            unknown: "warning",
            offline: "neutral",
            cancelled: "neutral",
            running: "info",
            queued: "neutral",
        });
    });

    it("is not failed while it waits for an approval, though the server counts it so", () => {
        expect(hostOutcome(host("failed", { code: "needs_approval" }))).toBe("needs_approval");
        expect(hostOutcome(host("failed", { code: "incompatible" }))).toBe("failed");
        const t = task({ succeeded: 1, failed: 3 }, { codes: { needs_approval: 2, incompatible: 1 } });
        expect(outcomeCounts(t).map((c) => `${c.count} ${c.label}`)).toEqual(["1 Succeeded", "1 Failed", "2 Needs approval"]);
        expect(outcomeStates(["offline", "failed", "needs_approval"])).toEqual([
            "offline",
            "failed:!needs_approval",
            "failed:needs_approval",
        ]);
    });

    it("lists only the outcomes that have hosts", () => {
        const t = task({ queued: 0, succeeded: 2, unknown: 1, running: 3 });
        expect(outcomeCounts(t).map((c) => `${c.count} ${c.label}`)).toEqual(["2 Succeeded", "1 Unknown", "3 Running"]);
        expect(hostsDone(t)).toBe(3);
    });
});

describe("the state of a task", () => {
    it.each<[BulkTask, string, string]>([
        [task({ running: 1, failed: 1 }, { state: "running" }), "Running", "info"],
        [task({ running: 1, cancelled: 1 }, { state: "running", cancelled_at_ms: 2 }), "Stopping", "info"],
        [task({ succeeded: 3 }), "Finished", "success"],
        [task({ succeeded: 2, offline: 1 }), "Finished", "neutral"],
        [task({ succeeded: 2, unknown: 1 }), "Finished", "warning"],
        [task({ succeeded: 1, unknown: 1, failed: 1 }), "Finished", "danger"],
        [task({ succeeded: 1, failed: 2 }, { codes: { needs_approval: 2 } }), "Finished", "warning"],
        [task({ succeeded: 1, failed: 2 }, { codes: { needs_approval: 1 } }), "Finished", "danger"],
        [task({ succeeded: 1, cancelled: 1 }, { cancelled_at_ms: 2 }), "Cancelled", "neutral"],
    ])("%#", (t, label, tone) => {
        expect(taskState(t)).toEqual({ label, tone });
    });

    it("has a title that says what it does", () => {
        expect(taskTitle(task({}))).toBe("uptime");
        expect(taskTitle(task({}, { title: "ls -la" }))).toBe("ls -la");
        expect(taskTitle(task({}, { kind: "agent_upgrade", title: "2.6.0 (stable)" }))).toBe("Upgrade agents to 2.6.0 (stable)");
        expect(taskTitle(task({}, { kind: "plugin_install", title: "x@1" }))).toBe("Install x@1");
        expect(taskTitle(task({}, { kind: "plugin_upgrade", title: "x@2" }))).toBe("Upgrade to x@2");
    });
});

describe("what became of a host", () => {
    it("says in words why nobody knows", () => {
        expect(hostSentence("exec", host("unknown", { code: "no_reply" }))).toBe(
            "The connection broke before the answer. The command may have run.",
        );
        expect(hostSentence("agent_upgrade", host("unknown", { code: "server_stopped" }))).toBe(
            "The server stopped meanwhile. It may have taken effect, or may still finish.",
        );
    });

    it("explains codes, plugin outcomes, exit codes and falls back to the server's text", () => {
        expect(hostSentence("exec", host("failed", { code: "agent_error", error: "host_look_only: exec is refused" }))).toBe(
            "This host is look only, so its agent refused this. That can only be changed on the host itself.",
        );
        expect(hostSentence("exec", host("offline"))).toBe("The agent was not connected. Nothing was sent.");
        expect(hostSentence("agent_upgrade", host("failed", { code: "busy", error: "x" }))).toBe(
            "Another task was already upgrading this agent.",
        );
        expect(hostSentence("exec", host("failed", { code: "exit_nonzero", exit_code: 3 }))).toBe("It ended with exit code 3.");
        expect(hostSentence("exec", host("failed", { code: "agent_error", error: "sh: not found" }))).toBe("sh: not found");
        expect(
            hostSentence(
                "plugin_install",
                host("failed", {
                    code: "incompatible",
                    plugin: { agent_id: "a", status: "incompatible", code: "needs_agent_upgrade", missing: ["fs"] },
                }),
            ),
        ).toMatch(/missing fs/);
    });

    it("follows an agent upgrade", () => {
        expect(
            hostSentence("agent_upgrade", host("running", { upgrade: { status: "in_progress", phase: "PHASE_DOWNLOAD", bytes_done: 1, bytes_total: 4 } })),
        ).toBe("Download, 25%");
        expect(hostSentence("agent_upgrade", host("succeeded", { upgrade: { status: "exited", phase: "", resolved_version: "2.6.0" } }))).toBe(
            "Installed 2.6.0. The agent restarts with it.",
        );
    });

    it("knows how much of the running hosts is done", () => {
        const half = host("running", { upgrade: { status: "in_progress", phase: "PHASE_DOWNLOAD", bytes_done: 1, bytes_total: 2 } });
        expect(runningPart([half])).toBe(0.5);
        expect(runningPart([half, host("running"), host("succeeded")])).toBe(0.25);
        expect(runningPart([])).toBe(0);
    });
});

describe("retrying", () => {
    it("ticks failed and offline hosts, and never the ones that may have run", () => {
        const choices = retryChoices(task({ succeeded: 1, failed: 2, offline: 3, cancelled: 4, unknown: 5 }));
        expect(choices.map((c) => [c.outcome, c.count, c.ticked])).toEqual([
            ["failed", 2, true],
            ["offline", 3, true],
            ["cancelled", 4, false],
            ["unknown", 5, false],
        ]);
        expect(choices[3]!.warning).toMatch(/may have run there already/);
    });

    it("ticks the only choice for a single host, unless it may have run", () => {
        const single = (counts: Record<string, number>) => retryChoices(task(counts, { hostname: "web-01" })).map((c) => c.ticked);
        expect(single({ cancelled: 1 })).toEqual([true]);
        expect(single({ unknown: 1 })).toEqual([false]);
    });

    it("has nothing to offer while it runs or when all succeeded", () => {
        expect(retryChoices(task({ failed: 1, running: 1 }, { state: "running", can_retry: false }))).toEqual([]);
        expect(retryChoices(task({ succeeded: 2 }))).toEqual([]);
    });

    it("leaves hosts that wait for an approval to the approval", () => {
        const kind = "plugin_upgrade";
        const waiting = task({ failed: 2 }, { kind, codes: { needs_approval: 2 } });
        expect(waitsForApproval(waiting)).toBe(true);
        expect(retryChoices(waiting)).toEqual([]);
        const [mixed] = retryChoices(task({ failed: 3 }, { kind, codes: { needs_approval: 2 } }));
        expect(mixed).toEqual({ outcome: "failed", count: 1, label: "that failed", ticked: true });
        expect(waitsForApproval({ ...waiting, state: "running" })).toBe(false);
    });

    it("says why a command with environment values cannot be repeated", () => {
        expect(noRetryReason(task({ failed: 1 }, { request: { env_names: ["TOKEN"] } }))).toMatch(/TOKEN/);
        expect(noRetryReason(task({ failed: 1 }, { request: {} }))).toBeUndefined();
    });
});

it("groups the hosts that wait for an approval by the digest of their change", () => {
    const waiting = (hostname: string, digest?: string) =>
        host("failed", {
            hostname,
            code: "needs_approval",
            plugin: { agent_id: hostname, status: "needs_approval", scope_change: digest ? ({ digest } as ScopeChange) : undefined },
        });
    const groups = approvalGroups([waiting("a", "d1"), host("succeeded"), waiting("b", "d2"), waiting("c", "d1"), waiting("d")]);
    expect(groups.map((g) => [g.change.digest, g.hosts.map((h) => h.hostname)])).toEqual([
        ["d1", ["a", "c"]],
        ["d2", ["b"]],
    ]);
});

it("decodes output as UTF-8", () => {
    expect(decodeOutput("aMOpbGxv")).toBe("héllo");
    expect(decodeOutput(undefined)).toBe("");
});
