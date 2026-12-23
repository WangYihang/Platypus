import { duration } from "@/lib/time";

import { ActivityItem, ActivityOutcome } from "../../lib/api";
import { t } from "@/i18n";

// Curated superset of categories the backend writes. Static so the filter
// dropdown renders before the first fetch; the underlying `q` text search
// is the escape hatch for anything not in this list.
export const CATEGORY_OPTIONS = [
    "auth",
    "session",
    "command",
    "file",
    "tunnel",
    "listener",
    "agent",
    "admin",
    "project",
    "server",
    "user",
];

export const OUTCOME_TONE: Record<ActivityOutcome, "success" | "warning" | "danger"> = {
    success: "success",
    denied: "warning",
    error: "danger",
};

const HOUR_MS = 60 * 60 * 1000;
const WITHIN_MS: Record<string, number> = { "24h": 24 * HOUR_MS, "7d": 7 * 24 * HOUR_MS, "30d": 30 * 24 * HOUR_MS };

/** The start of the last 24h, 7d or 30d; undefined, all time, for the rest. */
export function withinToFrom(within?: string): Date | undefined {
    const ms = WITHIN_MS[within ?? ""];
    return ms ? new Date(Date.now() - ms) : undefined;
}

// <1s → ms; 1–60s → seconds (one decimal); >60s → "Nm Ns".
export function formatDuration(ms: number): string {
    if (ms < 1000) return t("activities:duration.ms", { n: ms });
    if (ms < 60_000) return t("activities:duration.s", { n: (ms / 1000).toFixed(1) });
    const mins = Math.floor(ms / 60_000);
    const secs = Math.floor((ms % 60_000) / 1000);
    return `${duration("m", mins)} ${duration("s", secs)}`;
}

// Coalesced rows stand for several identical reads. Returns null for an
// ordinary row so callers render nothing extra.
export interface CoalescedRange {
    count: number;
    from: string;
    to: string;
}

export function coalescedRange(item: ActivityItem): CoalescedRange | null {
    const count = item.count ?? 1;
    if (count <= 1) return null;
    return {
        count,
        from: formatClock(item.first_at ?? item.at),
        to: formatClock(item.last_at ?? item.at),
    };
}

// HH:MM in local time; the coalescing window is minutes, so the date
// is in the row's "when" column already.
export function formatClock(iso: string): string {
    const d = new Date(iso);
    const pad = (n: number) => String(n).padStart(2, "0");
    return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
}
