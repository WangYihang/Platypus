// transfers.ts — REST + WS data layer for the file-transfer task list.
//
// Two pieces:
//
//   createTransfersStore({ projectId?, hostId? })
//     A scoped, observable list of transfers. The constructor decides
//     which REST endpoint to call (per-host > per-project > global)
//     based on the supplied filters; load() seeds the list from REST,
//     after which an internal WS subscription keeps it in sync.
//     Snapshot is sorted newest-first by started_at.
//
//   cancelTransfer({ projectId, transferId })
//     POSTs to the cancel endpoint; resolves on 202 Accepted, rejects
//     with the server's body text on any other status.
//
// Designed to be UI-framework agnostic — the React file browser and
// the future transfers tab both subscribe via the same store.

import { authFetch, authJSON } from "./auth";
import { NotifyEvent, onNotify } from "./notify";
import { MAX_PAGE_LIMIT, pagePath } from "./api/paging";

export type TransferDirection = "download" | "upload";
export type TransferKind = "file" | "archive" | "folder";
export type TransferStatus = "pending" | "running" | "done" | "failed" | "canceled";

export interface TransferItem {
    id: string;
    project_id: string;
    host_id: string;
    user_id: string;
    direction: TransferDirection;
    kind: TransferKind;
    format: string;
    paths: string[];
    status: TransferStatus;
    /** Uncompressed source bytes processed so far. Comparable to
     *  total_bytes — drives the percentage progress. */
    bytes_transferred: number;
    /** Bytes written through the HTTP response body (post-gzip /
     *  deflate for archive transfers, equal to bytes_transferred for
     *  plain ones). Drives compression ratio + network throughput. */
    wire_bytes: number;
    total_bytes: number;
    error_message?: string;
    started_at: string;
    finished_at?: string;
}

export interface TransfersStoreOptions {
    projectId?: string;
    hostId?: string;
}

export interface TransfersStore {
    /** Replace the in-memory list with the REST snapshot. Must be
     * called once before subscribers see any data. */
    load(): Promise<void>;
    /** Append the next (older) page; a no-op when hasMore() is false.
     * The server pages the list (#518). */
    loadMore(): Promise<void>;
    /** Whether the server has older rows than those loaded. */
    hasMore(): boolean;
    /** Current rows, newest-first. Returned array is a copy — safe
     * to mutate. */
    snapshot(): TransferItem[];
    /** Subscribe to changes. The callback fires after every WS event
     * that lands in scope. Returns an unsubscribe handle. */
    subscribe(fn: (rows: TransferItem[]) => void): () => void;
    /** Tear down the WS subscription. Idempotent. */
    dispose(): void;
}

/**
 * createTransfersStore wires up a REST seed + WS subscription scoped
 * to the supplied filters. Out-of-scope WS events are ignored so a
 * "this host's transfers" page doesn't churn on activity from other
 * hosts in the same project.
 */
export function createTransfersStore(opts: TransfersStoreOptions): TransfersStore {
    let rows: TransferItem[] = [];
    let nextCursor: string | undefined;
    const subscribers = new Set<(rows: TransferItem[]) => void>();
    let unsubWS: (() => void) | null = null;

    function notifyAll() {
        const snap = rows.slice();
        for (const fn of subscribers) {
            try {
                fn(snap);
            } catch (err) {
                // eslint-disable-next-line no-console
                console.error("transfers subscriber threw:", err);
            }
        }
    }

    function listURL(): string {
        if (opts.hostId && opts.projectId) {
            return `/api/v1/projects/${encodeURIComponent(opts.projectId)}/hosts/${encodeURIComponent(opts.hostId)}/transfers`;
        }
        if (opts.projectId) {
            return `/api/v1/projects/${encodeURIComponent(opts.projectId)}/transfers`;
        }
        return "/api/v1/transfers";
    }

    function inScope(it: TransferItem): boolean {
        if (opts.projectId && it.project_id !== opts.projectId) return false;
        if (opts.hostId && it.host_id !== opts.hostId) return false;
        return true;
    }

    function fetchPage(cursor?: string) {
        return authJSON<{ items?: TransferItem[]; next_cursor?: string }>(
            pagePath(listURL(), { limit: MAX_PAGE_LIMIT, cursor }),
        );
    }

    // merge upserts items by id and keeps rows newest-first by
    // started_at, ties broken by id (the server's order).
    function merge(items: TransferItem[]) {
        for (const it of items) {
            const idx = rows.findIndex((r) => r.id === it.id);
            if (idx >= 0) {
                rows[idx] = it;
            } else {
                rows.push(it);
            }
        }
        rows.sort((a, b) => {
            if (a.started_at === b.started_at) return a.id < b.id ? 1 : -1;
            return a.started_at < b.started_at ? 1 : -1;
        });
    }

    function applyEvent(it: TransferItem) {
        if (!inScope(it)) return;
        merge([it]);
        notifyAll();
    }

    function ensureSubscribed() {
        if (unsubWS) return;
        unsubWS = onNotify(NotifyEvent.FileTransferUpdated, (data: unknown) => {
            const it = data as TransferItem;
            if (!it || typeof it.id !== "string") return;
            applyEvent(it);
        });
    }

    return {
        async load() {
            // The newest page, as large as the server gives (#518).
            const resp = await fetchPage();
            rows = [];
            merge(resp.items || []);
            nextCursor = resp.next_cursor;
            ensureSubscribed();
            notifyAll();
        },
        async loadMore() {
            if (!nextCursor) return;
            const resp = await fetchPage(nextCursor);
            merge(resp.items || []);
            nextCursor = resp.next_cursor;
            notifyAll();
        },
        hasMore() {
            return !!nextCursor;
        },
        snapshot() {
            return rows.slice();
        },
        subscribe(fn) {
            subscribers.add(fn);
            ensureSubscribed();
            // Push the current snapshot immediately so subscribers
            // don't miss state-at-subscribe.
            try {
                fn(rows.slice());
            } catch (err) {
                // eslint-disable-next-line no-console
                console.error("transfers initial push:", err);
            }
            return () => subscribers.delete(fn);
        },
        dispose() {
            if (unsubWS) {
                unsubWS();
                unsubWS = null;
            }
            subscribers.clear();
        },
    };
}

export interface CancelTransferOptions {
    projectId: string;
    transferId: string;
}

export async function cancelTransfer(opts: CancelTransferOptions): Promise<void> {
    const resp = await authFetch(
        `/api/v1/projects/${encodeURIComponent(opts.projectId)}/transfers/${encodeURIComponent(opts.transferId)}/cancel`,
        { method: "POST" },
    );
    if (resp.status === 202) return;
    const body = await resp.text().catch(() => "");
    throw new Error(body || `cancel: HTTP ${resp.status}`);
}

// --- Throughput-pill helpers ----------------------------------------
//
// The status-bar throughput pill diffs the *total* uncompressed bytes
// across all transfers between two points in time. Both functions are
// pure so the rate maths is testable without DOM, and so the pill
// component stays focused on rendering.

export interface ThroughputSample {
    /** wall-clock millisecond timestamp the sample was taken at */
    ts: number;
    /** sum of bytes_transferred across all rows at `ts` */
    bytes: number;
}

/**
 * computeInstantaneousRate returns the byte-rate in B/s implied by
 * the supplied window of samples (oldest vs. newest). Returns null
 * when fewer than 2 samples have landed (we can't draw a slope from
 * a single point); clamps negative deltas to 0 so a counter reset —
 * e.g. the operator reloaded the page mid-transfer — surfaces as
 * "no rate" rather than a confusing negative value.
 */
export function computeInstantaneousRate(
    samples: ThroughputSample[],
): number | null {
    if (samples.length < 2) return null;
    const first = samples[0];
    const last = samples[samples.length - 1];
    const deltaMs = last.ts - first.ts;
    if (deltaMs <= 0) return null;
    const deltaBytes = last.bytes - first.bytes;
    if (deltaBytes < 0) return 0;
    return (deltaBytes * 1000) / deltaMs;
}

/**
 * pruneSamplesOlderThan returns the subset of `samples` whose
 * timestamps lie within `[now - windowMs, now]`. Used to keep the
 * sample ring bounded so the rate is "instantaneous" — i.e. only
 * reflects the last `windowMs` of activity.
 */
export function pruneSamplesOlderThan(
    samples: ThroughputSample[],
    now: number,
    windowMs: number,
): ThroughputSample[] {
    const cutoff = now - windowMs;
    return samples.filter((s) => s.ts >= cutoff && s.ts <= now);
}

// --- Display helpers --------------------------------------------------
//
// `bytes_transferred` is the meaningful progress numerator (uncompressed
// source bytes processed); `wire_bytes` is the post-encoding count
// (compressed for archive, equal otherwise). The handful of helpers
// below own every render decision so the status bar, drawer, and
// /transfers page stay consistent.

const TERMINAL_STATUSES: ReadonlySet<TransferStatus> = new Set([
    "done",
    "failed",
    "canceled",
]);

/**
 * transferDirectionTone returns a tone token for the leading icon
 * shared between the /transfers table and the drawer:
 *   * download → "success" (green) — bytes are arriving from the host
 *   * upload   → "info"    (blue)  — bytes are leaving to the host
 *
 * Pinned in transfers.test.ts so the two surfaces never drift. Both
 * call sites map the tone to a `palette.<tone>` colour locally; a
 * tone string instead of a colour value keeps the helper independent
 * of the theme module.
 */
export type TransferDirectionTone = "success" | "info";

export function transferDirectionTone(it: TransferItem): TransferDirectionTone {
    return it.direction === "upload" ? "info" : "success";
}

/**
 * transferProgressPct is the canonical "what does the bar render?"
 * helper. Returns:
 *   * `null` for indeterminate progress (running with no known total —
 *     happens only when the pre-scan failed)
 *   * `100` for terminal `done` rows regardless of byte mismatch
 *   * the clamped 0..100 percentage otherwise
 *
 * The clamp matters because the agent's source counter is sampled
 * asynchronously and may briefly exceed the pre-scan total when files
 * grow during the walk.
 */
export function transferProgressPct(it: TransferItem): number | null {
    if (it.status === "done") return 100;
    if (it.total_bytes <= 0) return null;
    const raw = (it.bytes_transferred / it.total_bytes) * 100;
    return Math.max(0, Math.min(100, Math.floor(raw)));
}

/**
 * transferCompressionRatio returns the ratio of *wire bytes* to *source
 * bytes* — i.e. how much smaller (or bigger, for tar headers) the
 * encoded body was than the raw input. Returns `null` when there's
 * nothing meaningful to display: no source bytes seen yet, or the two
 * counters are equal (plain transfers). Values <1 mean compression
 * happened; values >1 mean the encoding added overhead (rare —
 * uncompressed `tar` of many tiny files).
 */
export function transferCompressionRatio(it: TransferItem): number | null {
    if (it.bytes_transferred <= 0) return null;
    if (it.wire_bytes === it.bytes_transferred) return null;
    return it.wire_bytes / it.bytes_transferred;
}

/**
 * transferAverageSpeed returns the average source-byte throughput in
 * bytes per second over the transfer's wall-clock lifetime. We use
 * source bytes (not wire bytes) because that's what the operator
 * intuitively cares about — "how fast is my data being processed" —
 * regardless of the on-the-wire compression ratio.
 *
 * Returns `null` for rows that haven't accumulated enough wall time
 * (<250 ms — speed swings wildly while the first chunk is in flight)
 * or have no progress yet.
 */
export function transferAverageSpeed(it: TransferItem, now: Date = new Date()): number | null {
    if (it.bytes_transferred <= 0) return null;
    const started = Date.parse(it.started_at);
    if (Number.isNaN(started)) return null;
    let end: number;
    if (TERMINAL_STATUSES.has(it.status) && it.finished_at) {
        end = Date.parse(it.finished_at);
        if (Number.isNaN(end)) end = now.getTime();
    } else {
        end = now.getTime();
    }
    const elapsedMs = end - started;
    if (elapsedMs < 250) return null;
    return (it.bytes_transferred * 1000) / elapsedMs;
}

/**
 * formatBytesPerSec turns a bytes/sec number into a short human label
 * ("1.2 MB/s"). Mirrors formatBytes' unit ladder.
 */
export function formatBytesPerSec(n: number | null): string {
    if (n === null || !Number.isFinite(n) || n <= 0) return "—";
    return `${formatBytes(n)}/s`;
}

/**
 * formatCompressionRatio renders the ratio as a percentage of the
 * source ("32%" means the wire body was 32% of the source — a 3.1×
 * shrink). Above 100% means the encoding added overhead, which is
 * also worth surfacing (uncompressed tar of many tiny files).
 */
export function formatCompressionRatio(ratio: number | null): string {
    if (ratio === null || !Number.isFinite(ratio) || ratio <= 0) return "—";
    return `${Math.round(ratio * 100)}%`;
}

function formatBytes(n: number): string {
    if (!Number.isFinite(n) || n <= 0) return "0 B";
    const units = ["B", "KB", "MB", "GB", "TB"];
    let idx = 0;
    let v = n;
    while (v >= 1024 && idx < units.length - 1) {
        v /= 1024;
        idx++;
    }
    return `${v.toFixed(v >= 100 || idx === 0 ? 0 : 1)} ${units[idx]}`;
}

/**
 * transferDisplaySize formats the size cell. Hides the denominator
 * when total is unknown OR when the numerator overshoots — so the
 * operator sees a monotonically growing number rather than a fake
 * "X / Y" mismatch.
 */
export function transferDisplaySize(it: TransferItem): string {
    const transferred = formatBytes(it.bytes_transferred);
    const knownTotal = it.total_bytes > 0;
    const overshoot = knownTotal && it.bytes_transferred > it.total_bytes;
    if (!knownTotal || overshoot) return transferred;
    return `${transferred} / ${formatBytes(it.total_bytes)}`;
}

/**
 * transferElapsed returns a short wall-clock duration. For terminal
 * rows we use `finished_at - started_at`; for running rows we tick
 * against `now` (injected so tests don't have to fake Date).
 *
 * Format follows the existing host uptime convention:
 *   "Xs" / "Mm Ss" / "Hh Mm" — sub-minute precision drops past 1h.
 */
export function transferElapsed(it: TransferItem, now: Date = new Date()): string {
    const started = Date.parse(it.started_at);
    if (Number.isNaN(started)) return "—";
    let end: number;
    if (TERMINAL_STATUSES.has(it.status) && it.finished_at) {
        end = Date.parse(it.finished_at);
        if (Number.isNaN(end)) end = now.getTime();
    } else {
        end = now.getTime();
    }
    const secs = Math.max(0, Math.floor((end - started) / 1000));
    if (secs < 60) return `${secs}s`;
    const mins = Math.floor(secs / 60);
    if (mins < 60) return `${mins}m ${secs % 60}s`;
    const hours = Math.floor(mins / 60);
    return `${hours}h ${mins % 60}m`;
}
