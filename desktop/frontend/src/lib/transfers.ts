// The list of transfers, from REST and kept current over the WebSocket: of a host, a
// project or all, newest first. cancelTransfer resolves when the server accepted it and
// rejects with its text.

import { authFetch, authJSON } from "./auth";
import { formatUptimeSeconds } from "./format";
import { NotifyEvent, onConnectionStateChange, onNotify } from "./notify";
import { MAX_PAGE_LIMIT, type Page, pagePath } from "./api/paging";

export type TransferDirection = "download" | "upload";
export type TransferKind = "file" | "archive" | "folder";
export type TransferStatus = "pending" | "running" | "done" | "failed" | "canceled";

export interface TransferItem {
    id: string;
    project_id: string;
    host_id: string;
    /** Only in a REST list, not in an update event. */
    host_name?: string;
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
    /** Where the file of an upload was dropped. */
    origin?: "terminal" | "desktop";
    /** Of an upload in parts that has not ended. */
    upload?: TransferUpload;
}

export interface TransferUpload {
    /** Name of the file where it comes from. */
    file_name: string;
    part_size: number;
    /** So many bytes are on the host for good. */
    received: number;
    state: "open" | "finishing" | "target_changed";
    /** Why it could not be finished. */
    error?: string;
    last_active_at: string;
    expires_at: string;
}

export interface TransfersStoreOptions {
    projectId?: string;
    hostId?: string;
}

export interface TransfersStore {
    /** Replace the in-memory list with the REST snapshot. Must be
     * called once before subscribers see any data. */
    load(): Promise<void>;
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
        const offs = [
            onNotify(NotifyEvent.FileTransferUpdated, (data: unknown) => {
                const it = data as TransferItem;
                if (!it || typeof it.id !== "string") return;
                applyEvent(it);
            }),
            // What happened while the events were cut off.
            onConnectionStateChange((_, state) => {
                if (state === "connected") load().catch(() => {});
            }),
        ];
        unsubWS = () => offs.forEach((off) => off());
    }

    async function load() {
        // The newest page, as large as the server gives (#518).
        const resp = await authJSON<{ items?: TransferItem[] }>(pagePath(listURL(), { limit: MAX_PAGE_LIMIT }));
        rows = [];
        merge(resp.items || []);
        ensureSubscribed();
        notifyAll();
    }

    return {
        load,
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

export interface TransferQuery {
    /** A substring of the paths. */
    q?: string;
    host_id?: string;
    status?: string;
    direction?: string;
}

/** One page of a project's transfers, newest first. */
export async function listTransfers(projectId: string, query: TransferQuery, cursor?: string): Promise<Page<TransferItem>> {
    const p = new URLSearchParams(Object.entries(query).filter(([, value]) => value));
    return authJSON(pagePath(`/api/v1/projects/${encodeURIComponent(projectId)}/transfers?${p}`, { cursor }));
}

export interface CancelTransferOptions {
    projectId: string;
    transferId: string;
}

export async function cancelTransfer(opts: CancelTransferOptions): Promise<void> {
    await authFetch(
        `/api/v1/projects/${encodeURIComponent(opts.projectId)}/transfers/${encodeURIComponent(opts.transferId)}/cancel`,
        { method: "POST" },
    );
}

// --- Display helpers --------------------------------------------------
//
// `bytes_transferred` is the meaningful progress numerator (uncompressed
// source bytes processed); `wire_bytes` is the post-encoding count
// (compressed for archive, equal otherwise). The handful of helpers
// below own every render decision so the status bar, drawer, and
// /transfers page stay consistent.

export const TERMINAL_STATUSES: ReadonlySet<TransferStatus> = new Set([
    "done",
    "failed",
    "canceled",
]);

/** The tone of the icon of a transfer: green for a download, blue for an upload. */
export type TransferDirectionTone = "success" | "info";

export function transferDirectionTone(it: TransferItem): TransferDirectionTone {
    return it.direction === "upload" ? "info" : "success";
}

/**
 * The percentage for the bar: 100 when done, null when the total is unknown. It is clamped,
 * as files can grow after the total was counted.
 */
export function transferProgressPct(it: TransferItem): number | null {
    if (it.status === "done") return 100;
    if (it.total_bytes <= 0) return null;
    const raw = (it.bytes_transferred / it.total_bytes) * 100;
    return Math.max(0, Math.min(100, Math.floor(raw)));
}

/**
 * Sent bytes per source byte: below 1 it was compressed, above 1 tar added more than that.
 * null when nothing was read yet or both are equal.
 */
export function transferCompressionRatio(it: TransferItem): number | null {
    if (it.bytes_transferred <= 0) return null;
    if (it.wire_bytes === it.bytes_transferred) return null;
    return it.wire_bytes / it.bytes_transferred;
}

/**
 * Source bytes per second since the start, whatever the compression. null in the first 250
 * ms, when it jumps, and without progress.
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
    return formatUptimeSeconds(Math.max(0, (end - started) / 1000));
}
