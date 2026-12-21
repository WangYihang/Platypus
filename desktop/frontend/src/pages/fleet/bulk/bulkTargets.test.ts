import { describe, expect, it } from "vitest";

import type { BulkExecResult, Host } from "@/lib/api";

import type { BulkInstallRow, ScopeChange } from "@/lib/api/agents/plugins";

import {
    approvalGroups,
    classifyExecRow,
    commandFromLine,
    countExecOutcomes,
    countInstallOutcomes,
    installStatusLabel,
    decodeOutput,
    mergeBulkRows,
    selectorLabel,
    targetsFromHosts,
} from "./bulkTargets";

const host = (id: string, agent_id?: string) => ({ id, agent_id }) as Host;

describe("bulkTargets", () => {
    it("targetsFromHosts drops hosts without an agent and repeats, keeping order", () => {
        expect(targetsFromHosts([host("h1", "a1"), host("h2"), host("h3", "a3"), host("h4", "a1"), host("h5", "")])).toEqual([
            "a1",
            "a3",
        ]);
        expect(targetsFromHosts([])).toEqual([]);
    });

    it("selectorLabel prefixes each tag filter", () => {
        expect(selectorLabel(["env=prod", "role"])).toBe("tag:env=prod,tag:role");
        expect(selectorLabel([])).toBe("");
    });

    it("classifyExecRow tells success, command failure, failure and offline apart", () => {
        const row = (r: Partial<BulkExecResult>): BulkExecResult => ({ agent_id: "a", ok: true, ...r });
        expect(classifyExecRow(row({}))).toBe("succeeded");
        expect(classifyExecRow(row({ exit_code: 0 }))).toBe("succeeded");
        expect(classifyExecRow(row({ exit_code: 2 }))).toBe("command_failed");
        expect(classifyExecRow(row({ ok: false, error: "exec: not found" }))).toBe("failed");
        expect(classifyExecRow(row({ ok: false, error: "agent_offline: a" }))).toBe("offline");
        expect(
            countExecOutcomes([row({}), row({ exit_code: 1 }), row({ ok: false, error: "agent_offline: b" })]),
        ).toEqual({ succeeded: 1, command_failed: 1, failed: 0, offline: 1 });
    });

    it("decodeOutput reads base64 as UTF-8", () => {
        expect(decodeOutput(btoa("hello\n"))).toBe("hello\n");
        // "héllo" in UTF-8.
        expect(decodeOutput("aMOpbGxv")).toBe("héllo");
        expect(decodeOutput(undefined)).toBe("");
    });

    it("commandFromLine runs through sh -c or splits on spaces", () => {
        expect(commandFromLine("  uptime && df -h ", true)).toEqual({ command: "sh", args: ["-c", "uptime && df -h"] });
        expect(commandFromLine("ls  -la /tmp", false)).toEqual({ command: "ls", args: ["-la", "/tmp"] });
    });

    it("counts bulk install outcomes and names incompatible hosts by what would help", () => {
        expect(
            countInstallOutcomes([
                { agent_id: "a", status: "installed" },
                { agent_id: "b", status: "incompatible", code: "needs_agent_upgrade" },
                { agent_id: "c", status: "offline" },
                { agent_id: "d", status: "installed" },
            ]),
        ).toEqual({
            installed: 2,
            failed: 0,
            incompatible: 1,
            offline: 1,
            in_progress: 0,
            needs_approval: 0,
            up_to_date: 0,
        });
        expect(installStatusLabel({ agent_id: "b", status: "incompatible", code: "needs_agent_upgrade" })).toBe("needs agent upgrade");
        expect(installStatusLabel({ agent_id: "b", status: "incompatible", code: "unsupported_plugin" })).toBe("unsupported");
        expect(installStatusLabel({ agent_id: "e", status: "in_progress" })).toBe("outcome unknown");
    });
});

describe("scope approvals (#475)", () => {
    const change = (digest: string) => ({ digest, plugin_id: "x" }) as ScopeChange;
    const rows: BulkInstallRow[] = [
        { agent_id: "a1", status: "needs_approval", scope_change: change("d1") },
        { agent_id: "a2", status: "installed" },
        { agent_id: "a3", status: "needs_approval", scope_change: change("d2") },
        { agent_id: "a4", status: "needs_approval", scope_change: change("d1") },
        { agent_id: "a5", status: "needs_approval" },
    ];

    it("approvalGroups groups hosts by the digest of their change", () => {
        expect(approvalGroups(rows).map((g) => [g.change.digest, g.agentIDs])).toEqual([
            ["d1", ["a1", "a4"]],
            ["d2", ["a3"]],
        ]);
    });

    it("mergeBulkRows replaces the rows of the agents run again", () => {
        const merged = mergeBulkRows(rows, [{ agent_id: "a4", status: "installed" }]);
        expect(merged.map((r) => `${r.agent_id}:${r.status}`)).toEqual([
            "a1:needs_approval",
            "a2:installed",
            "a3:needs_approval",
            "a4:installed",
            "a5:needs_approval",
        ]);
    });
});
