// The shell of a terminal. Without ?shell= the server tries those usual for the system
// (defaultShells in ./hostSystem). A named one is started as it is, and if the host lacks
// it the terminal closes with the error; the agent's allowlist still applies.
//
// The agent does not say which shells a host has, so the picker offers the usual ones and a
// path.

import { getActiveServerId } from "./servers";
import { hasControlChar, shellQuoted } from "./shellWord";
import { systemOf } from "./hostSystem";
import { t } from "@/i18n";

// DEFAULT_SHELL ("") means "let the server choose": no ?shell= sent.
export const DEFAULT_SHELL = "";

const MAX_SHELL_LEN = 256;

// shellName is the short name of a shell command: "/bin/bash" → "bash".
export function shellName(shell: string): string {
    return shell.split(/[/\\]/).pop() || shell;
}

// defaultShellLabel reads "Default (bash → sh)".
export function defaultShellLabel(os?: string): string {
    return t("common:shell.default", { shells: systemOf(os).defaultShells.map(shellName).join(" → ") });
}

const POSIX_SHELLS = new Set(["sh", "bash", "dash", "ash", "zsh", "ksh", "mksh"]);

// cdCommand is what to type into shell, the one that started, to go to a
// directory, or null if its name cannot be typed safely there. It ends as Enter
// does: a Windows console takes a line feed for another line of the command.
export function cdCommand(dir: string, shell: string): string | null {
    // Quotes do not hold what a terminal takes for a key, such as Ctrl-U.
    if (hasControlChar(dir)) return null;
    const name = shellName(shell).toLowerCase().replace(/\.exe$/, "");
    if (POSIX_SHELLS.has(name)) return `cd ${shellQuoted(dir)}\r`;
    if (name === "fish") return `cd '${dir.replace(/[\\']/g, "\\$&")}'\r`;
    // PowerShell takes the typographic quotes for quotes too.
    if (name === "powershell" || name === "pwsh") return `cd -LiteralPath '${dir.replace(/['\u2018-\u201b]/g, "$&$&")}'\r`;
    // cmd replaces %NAME% between quotes too, and nothing escapes it.
    if (name === "cmd") return /["%]/.test(dir) ? null : `cd /d "${dir}"\r`;
    // Other shells have quotes of their own, but these characters need none.
    return /^[\p{L}\p{N}/._+:@-]+$/u.test(dir) ? `cd ${dir}\r` : null;
}

// shellError mirrors the server's validateShell: it returns why a
// custom shell would be refused, or null when it is acceptable.
export function shellError(shell: string): string | null {
    if (shell === "") return t("common:shell.empty");
    if (shell.length > MAX_SHELL_LEN) return t("common:shell.tooLong", { n: MAX_SHELL_LEN });
    if (shell !== shell.trim()) return t("common:shell.spaces");
    if (hasControlChar(shell)) return t("common:shell.control");
    return null;
}

// The last shell chosen for a host, per server, like the drawer's
// own layout keys. "" (Default) is stored too, so picking Default
// again forgets an earlier explicit shell.
function shellKey(hostId: string): string | null {
    const server = getActiveServerId();
    return server ? `platypus.${server}.terminal.shell.${hostId}` : null;
}

export function rememberedShell(hostId: string): string {
    const key = shellKey(hostId);
    if (!key) return DEFAULT_SHELL;
    try {
        return localStorage.getItem(key) ?? DEFAULT_SHELL;
    } catch {
        return DEFAULT_SHELL;
    }
}

export function rememberShell(hostId: string, shell: string): void {
    const key = shellKey(hostId);
    if (!key) return;
    try {
        localStorage.setItem(key, shell);
    } catch {
        // ignore quota / disabled storage
    }
}
