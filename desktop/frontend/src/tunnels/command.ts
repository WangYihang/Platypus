import type { TunnelMode } from "@/lib/api";

// The command that opens a tunnel, from what the form has.

interface Target {
    host: string;
    port: number;
}

/** Splits "db.internal:5432" or "[fd00::1]:443"; null if it is neither.
 *  "host" is what a project's list calls the host itself, whose name is
 *  localhost there. */
export function parseTarget(text: string): Target | null {
    const m = /^(\[[0-9a-f:.]+\]|[\w.-]+):(\d{1,5})$/i.exec(text.trim());
    if (!m || !isPort(m[2]!)) return null;
    return { host: m[1] === "host" ? "localhost" : m[1]!, port: Number(m[2]) };
}

export const isPort = (text: string): boolean => /^\d{1,5}$/.test(text) && Number(text) >= 1 && Number(text) <= 65535;

const SOCKS_PORT = "1080";

/** The port to listen on if the user names none: the target's own, unless
 *  only root may take that one. "" without a target. */
export function usualPort(mode: TunnelMode, target: Target | null): string {
    if (mode === "socks") return SOCKS_PORT;
    if (!target) return "";
    return String(target.port < 1024 ? target.port + 8000 : target.port);
}

/** -L or -D with its value, or "" while something is missing or wrong. */
export function forwardFlag(mode: TunnelMode, target: Target | null, port: string): string {
    if (!isPort(port)) return "";
    if (mode === "socks") return `-D ${port}`;
    if (!target) return "";
    const arg = `${port}:${target.host}:${target.port}`;
    // A shell would take the brackets of an IPv6 address for a pattern.
    return arg.includes("[") ? `-L "${arg}"` : `-L ${arg}`;
}

export const forwardCommand = (flag: string, server: string, caFile?: string): string =>
    `platypus-cli forward ${flag} --server ${server}${caFile ? ` --ca ${caFile}` : ""}`;
