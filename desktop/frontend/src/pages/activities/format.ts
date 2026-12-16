import { ActivityItem, ActivityOutcome } from "../../lib/api";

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

export type TimeRange = "24h" | "7d" | "30d" | "all";

// "all" returns null so the server's "no from filter" branch fires.
export function rangeToFrom(range: TimeRange): Date | null {
    const now = Date.now();
    switch (range) {
        case "24h":
            return new Date(now - 24 * 60 * 60 * 1000);
        case "7d":
            return new Date(now - 7 * 24 * 60 * 60 * 1000);
        case "30d":
            return new Date(now - 30 * 24 * 60 * 60 * 1000);
        case "all":
            return null;
    }
}

// <1s → ms; 1–60s → seconds (one decimal); >60s → "Nm Ns".
export function formatDuration(ms: number): string {
    if (ms < 1000) return `${ms} ms`;
    if (ms < 60_000) return `${(ms / 1000).toFixed(1)} s`;
    const mins = Math.floor(ms / 60_000);
    const secs = Math.floor((ms % 60_000) / 1000);
    return `${mins}m ${secs}s`;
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

// Header count: "1,234 events", "10,000+ events" when the server capped
// the total, or how many rows are loaded when no total was asked for.
export function totalLabel(
    t: (key: string, opts: Record<string, unknown>) => string,
    items: ActivityItem[] | null,
    total: number | null,
    capped: boolean,
): string {
    if (items === null) return t("total.loading", {});
    if (total === null) return t("total.loaded", { n: items.length.toLocaleString() });
    return t(capped ? "total.capped" : "total.exact", { n: total.toLocaleString() });
}
