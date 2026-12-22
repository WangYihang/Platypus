import { beforeEach, describe, expect, it, vi } from "vitest";

const toastError = vi.fn();
vi.mock("sonner", () => ({ toast: { error: (...a: unknown[]) => toastError(...a) } }));
vi.mock("@/lib/servers", () => ({ getActiveServerId: () => "srv1" }));

import { rememberShell, rememberedShell } from "@/lib/terminalShells";
import { reportShellFailure } from "./reportShellFailure";

const FAILED = "shell_failed: spawn_pty: fork/exec /bin/zsh: no such file or directory";

beforeEach(() => {
    localStorage.clear();
    toastError.mockClear();
});

describe("reportShellFailure (#500)", () => {
    it("forgets a remembered shell that failed and says the next terminal uses the default", () => {
        rememberShell("h1", "/bin/zsh");
        reportShellFailure(FAILED, { host: { id: "h1" }, shell: "/bin/zsh" });
        expect(rememberedShell("h1")).toBe("");
        expect(toastError).toHaveBeenCalledWith("zsh could not start on this host", {
            description: "spawn_pty: fork/exec /bin/zsh: no such file or directory · next terminal will use the host's default",
        });
    });

    it("keeps the host's remembered shell when a just-picked shell fails", () => {
        rememberShell("h1", "/bin/sh");
        reportShellFailure(FAILED, { host: { id: "h1" }, shell: "/bin/zsh" });
        expect(rememberedShell("h1")).toBe("/bin/sh");
        expect(toastError).toHaveBeenCalledWith("zsh could not start on this host", {
            description: "spawn_pty: fork/exec /bin/zsh: no such file or directory",
        });
    });

    it("does nothing for an ordinary close", () => {
        rememberShell("h1", "/bin/zsh");
        reportShellFailure("", { host: { id: "h1" }, shell: "/bin/zsh" });
        reportShellFailure("connection_moved", { host: { id: "h1" }, shell: "/bin/zsh" });
        expect(rememberedShell("h1")).toBe("/bin/zsh");
        expect(toastError).not.toHaveBeenCalled();
    });
});
