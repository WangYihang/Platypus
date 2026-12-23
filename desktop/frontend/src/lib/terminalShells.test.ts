// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("./servers", () => ({ getActiveServerId: () => "srv1" }));

import { systemOf } from "./hostSystem";
import {
    cdCommand,
    DEFAULT_SHELL,
    defaultShellLabel,
    rememberShell,
    rememberedShell,
    shellError,
    shellName,
} from "./terminalShells";

const shellChoices = (os?: string) => systemOf(os).shells;

describe("terminal shell choices (#500)", () => {
    it("offers Unix shells on Linux and on an unknown OS", () => {
        expect(shellChoices("linux")).toEqual(["/bin/bash", "/bin/sh", "/bin/zsh"]);
        expect(shellChoices(undefined)).toEqual(shellChoices("linux"));
        expect(defaultShellLabel("linux")).toBe("Default (bash → sh)");
    });

    it("puts zsh first on macOS, as the server's default chain does", () => {
        expect(shellChoices("darwin")[0]).toBe("/bin/zsh");
        expect(defaultShellLabel("Darwin")).toBe("Default (zsh → bash → sh)");
    });

    it("offers PowerShell and cmd on Windows", () => {
        expect(shellChoices("windows")).toEqual(["powershell.exe", "pwsh.exe", "cmd.exe"]);
        expect(defaultShellLabel("windows")).toBe("Default (powershell.exe → cmd.exe)");
    });

    it("names a shell by its last path segment", () => {
        expect(shellName("/usr/bin/fish")).toBe("fish");
        expect(shellName("C:\\Windows\\System32\\cmd.exe")).toBe("cmd.exe");
    });

    it("rejects what the server's validateShell rejects", () => {
        expect(shellError("/usr/bin/fish")).toBeNull();
        expect(shellError("")).not.toBeNull();
        expect(shellError(" /bin/sh")).not.toBeNull();
        expect(shellError("/bin/sh\n")).not.toBeNull();
        expect(shellError("/bin/\u0007sh")).not.toBeNull();
        expect(shellError("/" + "a".repeat(256))).not.toBeNull();
    });
});

describe("going to a directory", () => {
    it.each([
        ["/bin/bash", "/a b/it's\\", "cd '/a b/it'\\''s\\'\r"],
        // fish takes a backslash between quotes for an escape.
        ["/usr/bin/fish", "/x\\';id;'", "cd '/x\\\\\\';id;\\''\r"],
        ["powershell.exe", "C:\\a & b\\it's", "cd -LiteralPath 'C:\\a & b\\it''s'\r"],
        // PowerShell ends a string at these as well.
        ["C:\\Program Files\\PowerShell\\7\\pwsh.exe", "C:\\a\u2019;b", "cd -LiteralPath 'C:\\a\u2019\u2019;b'\r"],
        ["CMD.EXE", "D:\\a & b", 'cd /d "D:\\a & b"\r'],
        ["cmd.exe", "D:\\%PATH%", null],
        ["cmd.exe", 'D:\\a"&b', null],
        ["/bin/tcsh", "/srv/数据-1", "cd /srv/数据-1\r"],
        ["/bin/tcsh", "/srv/a!b", null],
    ])("in %s to %s", (shell, dir, want) => {
        expect(cdCommand(dir, shell)).toBe(want);
    });

    it("types no control character into any shell", () => {
        for (const c of ["\x00", "\x03", "\n", "\r", "\x15", "\x1b", "\x7f", "\x80", "\x9b", "\x9f"]) {
            for (const shell of ["/bin/bash", "/usr/bin/fish", "pwsh.exe", "cmd.exe", "/bin/tcsh"]) {
                expect(cdCommand(`/a${c}id #`, shell), JSON.stringify(c)).toBeNull();
            }
        }
    });
});

describe("remembered shell per host", () => {
    beforeEach(() => localStorage.clear());

    it("defaults to the server's default and remembers a choice per host", () => {
        expect(rememberedShell("h1")).toBe(DEFAULT_SHELL);
        rememberShell("h1", "/bin/sh");
        expect(rememberedShell("h1")).toBe("/bin/sh");
        expect(rememberedShell("h2")).toBe(DEFAULT_SHELL);
        rememberShell("h1", DEFAULT_SHELL);
        expect(rememberedShell("h1")).toBe(DEFAULT_SHELL);
    });
});
