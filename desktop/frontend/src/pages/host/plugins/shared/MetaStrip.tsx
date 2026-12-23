// <MetaStrip> — the "Updated 12s ago · 30s ▾" strip rendered
// above any tabular / live data view.
//
// Two slots on the right, after the caller's own choices:
//   - relative "Updated …" indicator, sourced from the caller's
//     query.dataUpdatedAt and ticked every 5s so the string stays
//     current between refetches.
//   - auto-refresh interval picker (Off / 5s / 10s / 15s / 30s /
//     1m / 5m). The choice is owned by the caller via the
//     `useRefreshInterval` hook, which transparently persists per
//     (pluginID, agentID) to localStorage so it survives reloads.

import { type ReactNode, useEffect, useState } from "react";

import { Label } from "@/components/ui/label";
import OptionSelect from "@/components/OptionSelect";
import { duration } from "@/lib/time";
import { t, useT } from "@/i18n";

// 15s is included so Network (refreshMs=15000) lands on a fixed
// option rather than rendering as a blank <select>; 30s/60s cover
// Services and Filesystems respectively. If a caller's default
// drifts outside this set, MetaStrip falls back to appending the
// orphan value as a synthetic option.
export const INTERVAL_OPTIONS: ReadonlyArray<{ ms: number; label: () => string }> = [
    { ms: 0, label: () => t("system:shared.refresh.off") },
    { ms: 5000, label: () => duration("s", 5) },
    { ms: 10000, label: () => duration("s", 10) },
    { ms: 15000, label: () => duration("s", 15) },
    { ms: 30000, label: () => duration("s", 30) },
    { ms: 60000, label: () => duration("m", 1) },
    { ms: 300000, label: () => duration("m", 5) },
];

const REFRESH_STORAGE_PREFIX = "rpc-refresh:";

function refreshStorageKey(pluginID: string, agentID: string): string {
    return `${REFRESH_STORAGE_PREFIX}${pluginID}:${agentID}`;
}

// localStorage may throw under private mode / quota / SSR; treat
// every failure as "no preference saved".
function readPersistedInterval(
    pluginID: string,
    agentID: string,
): number | null {
    try {
        const raw = window.localStorage.getItem(
            refreshStorageKey(pluginID, agentID),
        );
        if (raw === null) return null;
        const n = Number(raw);
        if (!Number.isFinite(n) || n < 0) return null;
        return n;
    } catch {
        return null;
    }
}

function writePersistedInterval(
    pluginID: string,
    agentID: string,
    ms: number | null,
): void {
    try {
        const key = refreshStorageKey(pluginID, agentID);
        if (ms === null) {
            window.localStorage.removeItem(key);
        } else {
            window.localStorage.setItem(key, String(ms));
        }
    } catch {
        // Swallow — operator preference is best-effort.
    }
}

export function formatRelativeAge(ageMs: number): string {
    if (ageMs < 5_000) return t("common:time.justNow");
    const ago = (unit: "s" | "m" | "h", ms: number) => t("common:time.ago", { time: duration(unit, Math.round(ageMs / ms)) });
    if (ageMs < 60_000) return ago("s", 1000);
    if (ageMs < 3_600_000) return ago("m", 60_000);
    return ago("h", 3_600_000);
}

// useRefreshInterval — co-located so callers that need polling
// behaviour (refetchInterval on a useQuery) get the same persisted
// state as the MetaStrip selector without re-implementing it.
//
//   const { effectiveMs, chooseInterval } = useRefreshInterval(
//       PLUGIN_ID, agentID, /* default */ 5000,
//   );
//   const query = useQuery({
//       ...,
//       refetchInterval: effectiveMs > 0 ? effectiveMs : false,
//   });
//   <MetaStrip
//       dataUpdatedAt={query.dataUpdatedAt}
//       intervalMs={effectiveMs}
//       onIntervalChange={chooseInterval}
//   />
export function useRefreshInterval(
    pluginID: string,
    agentID: string,
    defaultMs: number,
): { effectiveMs: number; chooseInterval: (ms: number) => void } {
    // null = no operator preference saved → use defaultMs. A
    // persisted 0 means the operator explicitly chose "Off"; that
    // survives even when it happens to match the default.
    const [override, setOverride] = useState<number | null>(() =>
        readPersistedInterval(pluginID, agentID),
    );
    const effectiveMs = override !== null ? override : defaultMs;

    function chooseInterval(ms: number) {
        setOverride(ms);
        writePersistedInterval(pluginID, agentID, ms);
    }

    return { effectiveMs, chooseInterval };
}

export interface MetaStripProps {
    dataUpdatedAt: number;
    intervalMs: number;
    onIntervalChange: (ms: number) => void;
    /** What else to choose, on the left. */
    children?: ReactNode;
}

export function MetaStrip({
    dataUpdatedAt,
    intervalMs,
    onIntervalChange,
    children,
}: MetaStripProps) {
    const t = useT();
    // Tick every 5s so the relative time string ("12s ago", "3m
    // ago", …) doesn't go stale between refetches.
    const [now, setNow] = useState(() => Date.now());
    useEffect(() => {
        const id = setInterval(() => setNow(Date.now()), 5000);
        return () => clearInterval(id);
    }, []);

    const updatedLabel =
        dataUpdatedAt > 0
            ? t("system:shared.refresh.updated", { when: formatRelativeAge(now - dataUpdatedAt) })
            : "";

    return (
        <div
            data-testid="rpc-meta-strip"
            className="flex flex-wrap items-center justify-end gap-x-4 gap-y-2 text-xs text-text-muted"
        >
            {children && <div className="mr-auto flex flex-wrap items-center gap-x-4 gap-y-2">{children}</div>}
            <div className="flex items-center gap-2">
                <span aria-live="polite">{updatedLabel}</span>
                <Label htmlFor="rpc-refresh-interval" className="text-xs text-text-muted">
                    {t("system:shared.refresh.auto")}
                </Label>
                <OptionSelect
                    id="rpc-refresh-interval"
                    aria-label={t("system:shared.refresh.interval")}
                    size="sm"
                    value={String(intervalMs)}
                    onChange={(v) => onIntervalChange(Number(v))}
                    options={intervalOptions(intervalMs)}
                />
            </div>
        </div>
    );
}

// intervalOptions lists the choices, with a stored interval that is no
// longer one of them added.
function intervalOptions(current: number) {
    const known = INTERVAL_OPTIONS.some((o) => o.ms === current);
    const all = known
        ? INTERVAL_OPTIONS
        : [...INTERVAL_OPTIONS, { ms: current, label: () => duration("s", Math.round(current / 1000)) }];
    return all.map((o) => ({ value: String(o.ms), label: o.label() }));
}
