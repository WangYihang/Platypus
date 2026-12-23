// Shell choice for a terminal session (#500, on the #485 backend).
//
// The terminal WebSocket takes an optional ?shell=<command>. Without
// it the server picks a per-OS chain and starts the first shell the
// agent can (defaultShells in ./hostSystem). A named shell is taken
// verbatim with no fallback: if the host lacks it the terminal closes
// with the agent's error. The agent runs it directly (not through a
// shell), and its process allowlist still gates every command.
//
// The agent does not report which shells a host has, so the picker
// offers the usual ones for the host's OS plus a custom path.

import { getActiveServerId } from "./servers";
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

// cdCommand is what to type into the shell to go to a directory. The name of
// a directory must not be able to run anything. It ends as Enter does: a
// Windows console takes a line feed for another line of the command.
export function cdCommand(dir: string, os: string | undefined, shell: string): string {
    if (!systemOf(os).drives) return `cd '${dir.replace(/'/g, "'\\''")}'\r`;
    // No name on Windows has a double quote.
    if (/^cmd(\.exe)?$/i.test(shellName(shell))) return `cd /d "${dir}"\r`;
    // PowerShell takes the typographic quotes for quotes too.
    return `cd -LiteralPath '${dir.replace(/['\u2018-\u201b]/g, "$&$&")}'\r`;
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

function hasControlChar(s: string): boolean {
    for (let i = 0; i < s.length; i++) {
        const c = s.charCodeAt(i);
        if (c < 0x20 || c === 0x7f) return true;
    }
    return false;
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
