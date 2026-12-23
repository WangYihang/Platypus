import type { ReactNode } from "react";

import type { Host } from "@/lib/api";
import { duration, hostOnline } from "@/lib/time";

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

// latencyText is the round trip to an online host's agent, "42 ms", or
// undefined where there is none to show.
export function latencyText(host: Host): string | undefined {
    if (host.latency_ms === undefined || !hostOnline(host)) return undefined;
    return host.latency_ms === 0 ? "<1 ms" : `${host.latency_ms} ms`;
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
    if (d) parts.push(duration("d", d));
    if (h || d) parts.push(duration("h", h));
    if (!d) parts.push(duration("m", m));
    return parts.join(" ");
}
