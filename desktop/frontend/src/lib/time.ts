// Small helpers for relative-time rendering. Extracted so the three
// places that used to inline dayjs + relativeTime share one import.

import dayjs from "dayjs";
import relativeTime from "dayjs/plugin/relativeTime";
import type { Tone } from "@/layout/theme";

dayjs.extend(relativeTime);

// A host is "online" if its newest session's last_seen_at falls within
// this window. Matches the 60s cadence the agent keepalive runs at.
export const ONLINE_WINDOW_MS = 60_000;

// fromNow renders an ISO-8601 timestamp (or Date) as "3 minutes ago".
// Returns "—" for missing input so callers can always splice the result
// into a UI cell.
export function fromNow(value: string | Date | null | undefined): string {
    if (!value) return "—";
    return dayjs(value).fromNow();
}

// ago renders how long since a timestamp: "3 hours", "a day".
export function ago(value: string | Date): string {
    return dayjs(value).fromNow(true);
}

// JUST_NOW_MS is the window under which fromNowPrecise collapses to
// "just now": a value this fresh is effectively the current moment, and
// an online host's heartbeat keeps its last_seen_at inside it.
export const JUST_NOW_MS = 5_000;

// fromNowPrecise renders a timestamp as a two-unit relative time —
// "1d 23h ago", "24m 12s ago", "3h 5m ago", or "in 2h 10m" for a future
// time — so a cell is more precise than dayjs's single-unit "a day ago"
// (#494). Anything within JUST_NOW_MS reads "just now", and missing or
// unparseable input reads "—". `now` is injectable for deterministic
// tests.
export function fromNowPrecise(
    value: string | Date | null | undefined,
    now: Date = new Date(),
): string {
    if (!value) return "—";
    const t = new Date(value).getTime();
    if (!Number.isFinite(t)) return "—";
    const deltaMs = now.getTime() - t;
    if (Math.abs(deltaMs) < JUST_NOW_MS) return "just now";
    const magnitude = formatSeconds(Math.floor(Math.abs(deltaMs) / 1000));
    return deltaMs >= 0 ? `${magnitude} ago` : `in ${magnitude}`;
}

// absoluteTimestamp renders the full local and UTC time for a hover
// tooltip beside a relative time, e.g.
// "12/20/2026, 3:29:59 PM (local) · 2026-12-20T15:29:59.572Z (UTC)".
// Missing or unparseable input reads "—".
export function absoluteTimestamp(value: string | Date | null | undefined): string {
    if (!value) return "—";
    const d = new Date(value);
    if (!Number.isFinite(d.getTime())) return "—";
    return `${d.toLocaleString()} (local) · ${d.toISOString()} (UTC)`;
}

// isOnline decides the green/grey presence dot. Accepts a loosely-typed
// timestamp for ergonomic use directly with response bodies.
export function isOnline(lastSeenAt: string | Date | null | undefined): boolean {
    if (!lastSeenAt) return false;
    const t = new Date(lastSeenAt).getTime();
    return Number.isFinite(t) && Date.now() - t < ONLINE_WINDOW_MS;
}

// HostPresence is the slice of a host row presence needs.
export interface HostPresence {
    online?: boolean;
    last_seen_at?: string | null;
    approval_status?: string;
}

// hostOnline prefers the server's online flag: the host list is
// revalidated by ETag, so its last_seen_at may be older than the host's
// latest heartbeat while the host stays online. A host waiting for
// approval is never online.
export function hostOnline(h: HostPresence): boolean {
    if (hostPending(h)) return false;
    return h.online ?? isOnline(h.last_seen_at);
}

// hostPending says a host waits for an admin's approval: its agent has
// enrolled but may not connect.
export function hostPending(h: HostPresence): boolean {
    return h.approval_status === "pending";
}

// hostState is how a host's presence reads, for StatusDot and Badge.
export function hostState(h: HostPresence): { tone: Tone; label: string } {
    if (hostPending(h)) return { tone: "warning", label: "Pending approval" };
    return hostOnline(h)
        ? { tone: "success", label: "Online" }
        : { tone: "neutral", label: "Offline" };
}

// hostCounts splits a host list by presence; pending hosts are neither
// online nor offline.
export function hostCounts(hosts: readonly HostPresence[]) {
    let online = 0;
    let pending = 0;
    for (const h of hosts) {
        if (hostPending(h)) pending++;
        else if (hostOnline(h)) online++;
    }
    return { online, pending, offline: hosts.length - online - pending };
}

// hostLastSeen renders "last seen" for a host: just now while it is
// online (its heartbeat keeps last_seen_at within seconds), else the
// two-unit time since its last heartbeat ("1d 23h ago").
export function hostLastSeen(h: HostPresence): string {
    return hostOnline(h) ? "just now" : fromNowPrecise(h.last_seen_at);
}

// formatSeconds renders a non-negative integer second count as a human
// duration: "5m", "1h 30m", "2d 3h", "1w 2d", "—" for invalid / blank.
// Built for inline "= …" hints next to TTL inputs (F10) so users can
// type 86400 and see "= 1d" without doing the arithmetic. Caps at the
// two most-significant units to keep the hint terse.
export function formatSeconds(secs: number | null | undefined): string {
    if (secs === null || secs === undefined) return "—";
    if (!Number.isFinite(secs)) return "—";
    const n = Math.floor(secs);
    if (n < 0) return "—";
    if (n === 0) return "0s";

    const units: Array<[label: string, size: number]> = [
        ["w", 7 * 24 * 60 * 60],
        ["d", 24 * 60 * 60],
        ["h", 60 * 60],
        ["m", 60],
        ["s", 1],
    ];
    const parts: string[] = [];
    let rem = n;
    for (const [label, size] of units) {
        if (parts.length >= 2) break;
        const v = Math.floor(rem / size);
        if (v > 0) {
            parts.push(`${v}${label}`);
            rem -= v * size;
        } else if (parts.length > 0) {
            // Once we've emitted a larger unit, skip zeros until we
            // find the next non-zero or run out.
            continue;
        }
    }
    return parts.join(" ") || "0s";
}

// clockTime is a moment by the clock: "12:18 today", "9 Dec, 12:18", or
// with its year once that differs. Undefined for no or a broken time.
export function clockTime(value: string | number | Date | null | undefined, now: Date = new Date()): string | undefined {
    if (!value) return undefined;
    const t = dayjs(value);
    if (!t.isValid()) return undefined;
    if (t.isSame(now, "day")) return `${t.format("HH:mm")} today`;
    return t.format(t.isSame(now, "year") ? "D MMM, HH:mm" : "D MMM YYYY, HH:mm");
}

// dayToUnix parses a yyyy-mm-dd date input to unix seconds (start or end of day, UTC).
export function dayToUnix(day: string, endOfDay: boolean): number | undefined {
    if (!day) return undefined;
    const ms = Date.parse(`${day}T${endOfDay ? "23:59:59" : "00:00:00"}Z`);
    return Number.isNaN(ms) ? undefined : Math.floor(ms / 1000);
}
