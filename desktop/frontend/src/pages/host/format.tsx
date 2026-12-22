import type { ReactNode } from "react";

import type { Host } from "@/lib/api";

// Shared formatters for the Host detail surface (Info tab + cards).
// Local to pages/host/* because the table view (Fleet) renders the
// same fields with different humanisation (e.g. shorter "GB" vs.
// detailed "X / Y · Z %") and we don't want a single global helper
// to drift in either direction.

// formatBytes turns a byte count into a short human-friendly label
// (e.g. "124 GB"). Returns "—" for undefined / zero so tables align.
export function formatBytes(n?: number): string {
    if (!n || n <= 0) return "—";
    const units = ["B", "KB", "MB", "GB", "TB", "PB"];
    let i = 0;
    let v = n;
    while (v >= 1024 && i < units.length - 1) {
        v /= 1024;
        i++;
    }
    return `${v.toFixed(v >= 100 ? 0 : v >= 10 ? 1 : 2)} ${units[i]}`;
}

export function renderUptime(secs?: number, bootUnix?: number): ReactNode {
    if (!secs && !bootUnix) return "—";
    const s =
        secs ?? (bootUnix ? Math.max(0, Math.floor(Date.now() / 1000) - bootUnix) : 0);
    if (!s) return "—";
    const d = Math.floor(s / 86400);
    const h = Math.floor((s % 86400) / 3600);
    const m = Math.floor((s % 3600) / 60);
    const parts: string[] = [];
    if (d) parts.push(`${d}d`);
    if (h || d) parts.push(`${h}h`);
    if (!d) parts.push(`${m}m`);
    return parts.join(" ");
}

const OS_NAMES: Record<string, string> = { linux: "Linux", darwin: "macOS", windows: "Windows" };

// osName is "Ubuntu 24.04", or as much of it as the agent reported.
export function osName(host: Pick<Host, "os" | "platform" | "platform_version">): string {
    const platform = host.platform || OS_NAMES[host.os ?? ""] || host.os || "Unknown OS";
    return [platform[0].toUpperCase() + platform.slice(1), host.platform_version].filter(Boolean).join(" ");
}
