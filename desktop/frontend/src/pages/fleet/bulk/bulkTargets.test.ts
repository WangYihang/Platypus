import { describe, expect, it } from "vitest";

import type { BulkExecResult, Host } from "@/lib/api";

import {
    classifyExecRow,
    commandFromLine,
    countExecOutcomes,
    decodeOutput,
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
});
