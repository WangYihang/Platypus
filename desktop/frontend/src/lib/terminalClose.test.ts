import { describe, expect, it } from "vitest";
import { CONNECTION_MOVED, terminalClosedMessage } from "./terminalClose";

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

    it("keeps the plain message for any other close", () => {
        expect(terminalClosedMessage("")).toBe("\r\n[connection closed]\r\n");
        expect(terminalClosedMessage(undefined)).toBe("\r\n[connection closed]\r\n");
    });
});
