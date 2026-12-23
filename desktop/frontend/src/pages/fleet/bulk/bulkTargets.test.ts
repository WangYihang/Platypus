import { describe, expect, it } from "vitest";

import type { Host } from "@/lib/api";

import { commandFromLine, selectorLabel, targetsFromHosts } from "./bulkTargets";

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

    it("commandFromLine leaves the line to the shell or splits on spaces", () => {
        expect(commandFromLine("  uptime && df -h ", true)).toEqual({ command: "uptime && df -h", shell: true });
        expect(commandFromLine("ls  -la /tmp", false)).toEqual({ command: "ls", args: ["-la", "/tmp"] });
    });
});
