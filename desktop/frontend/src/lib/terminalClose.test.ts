import { describe, expect, it } from "vitest";
import { CONNECTION_MOVED, shellFailure, terminalClosedMessage } from "./terminalClose";

describe("terminalClosedMessage", () => {
    it("tells the user to reopen when a draining server moved the connection", () => {
        const msg = terminalClosedMessage(CONNECTION_MOVED);
        expect(msg).toContain("connection moved");
        expect(msg).toContain("Reopen the terminal");
    });

    it("recognises the desktop app's close error text", () => {
        const msg = terminalClosedMessage('failed to get reader: received close frame: status = StatusServiceRestart and reason = "connection_moved"');
        expect(msg).toContain("connection moved");
    });

    it("tells a replaced link from a lost one", () => {
        expect(terminalClosedMessage("agent_reconnected")).toContain("agent connected again");
        expect(terminalClosedMessage("link_lost")).toContain("connection to the host was lost");
    });

    it("says that the user's access ended", () => {
        expect(terminalClosedMessage("access_ended")).toContain("access to this host's terminal ended");
    });

    it("says that the project was deleted, also from the desktop app's error text", () => {
        for (const reason of ["ended", 'received close frame: status = StatusCode(4004) and reason = "ended"']) {
            expect(terminalClosedMessage(reason)).toContain("the project was deleted, and this host with it");
        }
    });

    it("keeps the plain message for any other close", () => {
        expect(terminalClosedMessage("exit:7")).toBe("\r\n[connection closed]\r\n");
        expect(terminalClosedMessage("")).toBe("\r\n[connection closed]\r\n");
        expect(terminalClosedMessage(undefined)).toBe("\r\n[connection closed]\r\n");
    });
});

describe("shell failures (#500)", () => {
    it("shows the agent's reason when the chosen shell could not start", () => {
        const reason = "shell_failed: spawn_pty: fork/exec /bin/fish: no such file or directory";
        expect(shellFailure(reason)).toBe("spawn_pty: fork/exec /bin/fish: no such file or directory");
        expect(terminalClosedMessage(reason)).toContain("the shell could not start: spawn_pty");
    });

    it("explains a container without a shell", () => {
        expect(shellFailure("shell_failed: the container has no shell")).toContain("neither bash nor sh");
    });

    it("is null for any other close", () => {
        expect(shellFailure("")).toBeNull();
        expect(shellFailure(undefined)).toBeNull();
        expect(shellFailure(CONNECTION_MOVED)).toBeNull();
    });
});
