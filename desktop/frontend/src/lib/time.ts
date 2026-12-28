// Small helpers for relative-time rendering. Extracted so the three
// places that used to inline dayjs + relativeTime share one import.

import dayjs from "dayjs";
import relativeTime from "dayjs/plugin/relativeTime";
import { locale, t } from "@/i18n";
import type { Tone } from "@/layout/theme";

dayjs.extend(relativeTime);

// fromNow renders an ISO-8601 timestamp (or Date) as "3 minutes ago".
// Returns "—" for missing input so callers can always splice the result
// into a UI cell.
export function fromNow(value: string | Date | null | undefined): string {
    if (!value) return "—";
    if (justAhead(Date.now() - new Date(value).getTime())) return t("common:time.justNow");
    return dayjs(value).fromNow();
}

/** fromNow for a time that is meant to be ahead, such as the next run. */
export const fromNowAhead = (value: string | Date) => dayjs(value).fromNow();

// justAhead: a little in the future, as the clock of the host or the server
// differs from that of the browser.
const justAhead = (sinceMs: number) => sinceMs < 0 && sinceMs > -60_000;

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
// time, but "3h ago" for 3h 7s — so a cell is more precise than dayjs's single-unit "a day ago"
// (#494). Anything within JUST_NOW_MS, or less than a minute ahead, reads "just now", and missing or
// unparseable input reads "—". `now` is injectable for deterministic
// tests.
export function fromNowPrecise(
    value: string | Date | null | undefined,
    now: Date = new Date(),
): string {
    if (!value) return "—";
    const at = new Date(value).getTime();
    if (!Number.isFinite(at)) return "—";
    const deltaMs = now.getTime() - at;
    if (Math.abs(deltaMs) < JUST_NOW_MS || justAhead(deltaMs)) return t("common:time.justNow");
    const time = units(Math.floor(Math.abs(deltaMs) / 1000), true);
    return t(deltaMs >= 0 ? "common:time.ago" : "common:time.in", { time });
}

/** How long ago that was in its largest unit, at most days: "12m ago". */
export function fromNowShort(value: string, now: Date): string {
    const secs = Math.floor((now.getTime() - new Date(value).getTime()) / 1000);
    if (secs < 60) return t("common:time.justNow");
    const time = secs >= 86_400 ? duration("d", Math.floor(secs / 86_400)) : secs >= 3_600 ? duration("h", Math.floor(secs / 3_600)) : duration("m", Math.floor(secs / 60));
    return t("common:time.ago", { time });
}

// absoluteTimestamp renders the full local and UTC time for a hover
// tooltip beside a relative time, e.g.
// "12/20/2026, 3:29:59 PM (local) · 2026-12-20T15:29:59.572Z (UTC)".
// Missing or unparseable input reads "—".
export function absoluteTimestamp(value: string | Date | null | undefined): string {
    if (!value) return "—";
    const d = new Date(value);
    if (!Number.isFinite(d.getTime())) return "—";
    return t("common:time.localAndUtc", { local: d.toLocaleString(locale()), utc: d.toISOString() });
}

// HostPresence is the slice of a host row presence needs.
export interface HostPresence {
    online?: boolean;
    /** Not online as the server had stopped, and not yet offline. */
    waiting?: boolean;
    last_seen_at?: string | null;
    approval_status?: string;
}

// hostOnline is the server's answer, the same everywhere. It cannot be
// told from last_seen_at: a host whose link just closed was seen just now,
// and a list that did not change keeps the old time of one that is there.
export function hostOnline(h: HostPresence): boolean {
    return h.online === true;
}

// hostPending says a host waits for an admin's approval: its agent has
// enrolled but may not connect.
export function hostPending(h: HostPresence): boolean {
    return h.approval_status === "pending";
}

// hostState is how a host's presence reads, for StatusDot and Badge.
export function hostState(h: HostPresence): { tone: Tone; label: string } {
    if (hostPending(h)) return { tone: "warning", label: t("common:host.pending") };
    if (h.waiting && !hostOnline(h)) return { tone: "info", label: t("common:host.waiting") };
    return hostOnline(h)
        ? { tone: "success", label: t("common:host.online") }
        : { tone: "neutral", label: t("common:host.offline") };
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

type DurationUnit = "w" | "d" | "h" | "m" | "s";

// duration is a number of one unit: "5m".
export const duration = (unit: DurationUnit, n: number) => t(`common:time.units.${unit}`, { n });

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
    return units(n, false);
}

/** The two largest units of a number of seconds. With nextOnly the second
 *  one only if it is the next smaller one: nobody needs the seconds of
 *  "3h 7s ago". */
function units(n: number, nextOnly: boolean): string {
    const all: Array<[unit: DurationUnit, size: number]> = [
        ["w", 7 * 24 * 60 * 60],
        ["d", 24 * 60 * 60],
        ["h", 60 * 60],
        ["m", 60],
        ["s", 1],
    ];
    const parts: string[] = [];
    let rem = n;
    for (const [unit, size] of all) {
        if (parts.length >= 2) break;
        const v = Math.floor(rem / size);
        if (v > 0) {
            parts.push(duration(unit, v));
            rem -= v * size;
        } else if (nextOnly && parts.length > 0) break;
    }
    return parts.join(" ") || duration("s", 0);
}

// clockTime is a moment by the clock: "12:18 today", "9 Dec, 12:18", or
// with its year once that differs. Undefined for no or a broken time.
export function clockTime(value: string | number | Date | null | undefined, now: Date = new Date()): string | undefined {
    if (!value) return undefined;
    const at = dayjs(value);
    if (!at.isValid()) return undefined;
    if (at.isSame(now, "day")) return at.format(t("common:time.formats.today"));
    return at.format(t(at.isSame(now, "year") ? "common:time.formats.thisYear" : "common:time.formats.anyYear"));
}

// dayToUnix parses a yyyy-mm-dd date input to unix seconds (start or end of day, UTC).
export function dayToUnix(day: string | undefined, endOfDay: boolean): number | undefined {
    if (!day) return undefined;
    const ms = Date.parse(`${day}T${endOfDay ? "23:59:59" : "00:00:00"}Z`);
    return Number.isNaN(ms) ? undefined : Math.floor(ms / 1000);
}
