// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";

const toastError = vi.fn();
vi.mock("sonner", () => ({ toast: { error: (...a: unknown[]) => toastError(...a) } }));
vi.mock("@/lib/servers", () => ({ getActiveServerId: () => "srv1" }));

import { rememberShell, rememberedShell } from "@/lib/terminalShells";
import { reportTerminalEnd } from "./reportTerminalEnd";

const FAILED = "shell_failed: spawn_pty: fork/exec /bin/zsh: no such file or directory";

beforeEach(() => {
    localStorage.clear();
    toastError.mockClear();
});

describe("a shell that could not start (#500)", () => {
    it("forgets a remembered shell that failed and says the next terminal uses the default", () => {
        rememberShell("h1", "/bin/zsh");
        reportTerminalEnd(FAILED, { host: { id: "h1" }, shell: "/bin/zsh" });
        expect(rememberedShell("h1")).toBe("");
        expect(toastError).toHaveBeenCalledWith("zsh could not start on this host", {
            description: "spawn_pty: fork/exec /bin/zsh: no such file or directory · next terminal will use the host's default",
        });
    });

    it("keeps the host's remembered shell when a just-picked shell fails", () => {
        rememberShell("h1", "/bin/sh");
        reportTerminalEnd(FAILED, { host: { id: "h1" }, shell: "/bin/zsh" });
        expect(rememberedShell("h1")).toBe("/bin/sh");
        expect(toastError).toHaveBeenCalledWith("zsh could not start on this host", {
            description: "spawn_pty: fork/exec /bin/zsh: no such file or directory",
        });
    });

    it("names the container that has none", () => {
        reportTerminalEnd("shell_failed: the container has no shell", { host: { id: "h1" }, shell: "", container: { name: "whoami" } });
        expect(toastError).toHaveBeenCalledWith("No terminal in whoami", expect.objectContaining({ description: expect.stringContaining("no shell") }));
    });

    it("does nothing for an ordinary close", () => {
        rememberShell("h1", "/bin/zsh");
        reportTerminalEnd("", { host: { id: "h1" }, shell: "/bin/zsh" });
        reportTerminalEnd("connection_moved", { host: { id: "h1" }, shell: "/bin/zsh" });
        expect(rememberedShell("h1")).toBe("/bin/zsh");
        expect(toastError).not.toHaveBeenCalled();
    });
});

describe("a terminal that lost its link", () => {
    const entry = { host: { id: "h1", hostname: "web-1" }, shell: "" };

    it("says that the agent connected again, and what it means if that repeats", () => {
        reportTerminalEnd("agent_reconnected", entry);
        expect(toastError).toHaveBeenCalledWith(
            "Terminal closed: the agent on web-1 connected again",
            expect.objectContaining({ duration: 20_000, description: expect.stringContaining("two agents") }),
        );
    });

    it("says that the connection was lost", () => {
        // The desktop app passes the Go client's error text.
        reportTerminalEnd('received close frame: status = StatusCode(4003) and reason = "link_lost"', entry);
        expect(toastError).toHaveBeenCalledWith(
            "Terminal closed: the connection to web-1 was lost",
            expect.objectContaining({ duration: 20_000 }),
        );
    });

    it("says that the project was deleted, and does not ask to wait for it", () => {
        reportTerminalEnd("ended", entry);
        expect(toastError).toHaveBeenCalledWith("Terminal closed: the project of web-1 was deleted", {
            id: "terminal-link:h1",
            duration: 20_000,
            description: "The host is no longer in Platypus, and its agent is disconnected.",
        });
    });

    it("says that the user's access ended", () => {
        reportTerminalEnd("access_ended", entry);
        expect(toastError).toHaveBeenCalledWith(
            "Terminal closed: your access to web-1 ended",
            expect.objectContaining({ duration: 20_000, description: expect.stringContaining("signed out") }),
        );
    });

    it("shows one toast for all the terminals a break ends", () => {
        reportTerminalEnd("agent_reconnected", entry);
        reportTerminalEnd("agent_reconnected", { ...entry, shell: "/bin/zsh" });
        const ids = toastError.mock.calls.map((c) => (c[1] as { id: string }).id);
        expect(new Set(ids).size).toBe(1);
    });
});
