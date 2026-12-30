import { describe, expect, it } from "vitest";

import { accessAs } from "@/testing/access";

import { humanizeError } from "./humanizeError";
import { accessOnHost, lookOnlyOff, lookOnlyRefusal } from "./lookOnly";
import type { Permission } from "./permissions";
import { terminalClosedMessage } from "./terminalClose";

const all = accessAs("admin");

describe("a look-only host", () => {
    it("lets nobody do what its agent refuses", () => {
        const access = accessOnHost(all, { look_only: true });
        const refused: Permission[] = ["hosts:exec", "files:write", "files:delete", "tunnels:open", "desktops:open", "plugins:manage"];
        for (const p of refused) {
            expect(access.can(p), p).toBe(false);
            expect(access.need(p)).toMatch(/look only/);
        }
        for (const p of ["hosts:manage", "hosts:upgrade", "hosts:logs"] as const) expect(access.can(p), p).toBe(true);
    });

    it("changes nothing on another host", () => {
        expect(accessOnHost(all, { look_only: false })).toBe(all);
        expect(accessOnHost(all)).toBe(all);
    });

    it("is ended by a command with the path of the agent", () => {
        expect(lookOnlyOff({ os: "linux", current_user: "root" })).toBe("sudo -H sh -c '~root/.platypus/agent/bin/platypus-agent look-only off'");
        expect(lookOnlyOff({ os: "darwin", current_user: "pat" })).toBe("~/.platypus/agent/bin/platypus-agent look-only off");
        expect(lookOnlyOff({ os: "windows" })).toContain("\\Platypus\\platypus-agent.exe\" look-only off; Restart-Service platypus-agent");
    });

    it("has one sentence for its refusal, however it comes", () => {
        const said = /^This host is look only, so its agent refused this\./;
        expect(lookOnlyRefusal("agent_error: host_look_only: exec is refused")).toMatch(said);
        expect(humanizeError(new Error("rpc: host_look_only: exec is refused"))).toMatch(said);
        expect(terminalClosedMessage("shell_failed: host_look_only: terminals are refused")).toContain("This host is look only");
        expect(lookOnlyRefusal("root:/root/.ssh/id_ed25519: host_look_only: path not readable on a look-only host for this method")).toBe(
            "root:/root/.ssh/id_ed25519: not read, as the host is look only",
        );
        expect(lookOnlyRefusal("permission denied")).toBeUndefined();
        expect(lookOnlyRefusal()).toBeUndefined();
    });
});
