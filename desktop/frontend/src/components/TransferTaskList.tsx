import { Fragment, useEffect, useMemo, useState } from "react";
import { ArrowDownToLine, ArrowUpFromLine, ChevronRight } from "lucide-react";

import { palette, radius } from "../layout/theme";
import { type Host, listHosts } from "../lib/api";
import LoadMoreButton from "@/components/LoadMoreButton";
import {
    cancelTransfer,
    createTransfersStore,
    formatBytesPerSec,
    formatCompressionRatio,
    transferAverageSpeed,
    transferCompressionRatio,
    transferDirectionTone,
    transferDisplaySize,
    transferElapsed,
    transferProgressPct,
    type TransferItem,
    type TransferStatus,
} from "../lib/transfers";
import { Button } from "./ui/button";
import {
    detailCellStyle,
    detailRowStyle,
    inlineErrorCellStyle,
    inlineErrorRowStyle,
    pathInnerStyle,
    pathTextStyle,
    progressLabelStyle,
    progressTrackStyle,
    progressWrapperStyle,
    sizeMainStyle,
    sizeSubStyle,
    tableStyle,
    tdChevronStyle,
    tdNumStyle,
    tdPathStyle,
    tdStyle,
    thChevronStyle,
    thNumStyle,
    thStyle,
    trExpandedStyle,
    trStyle,
} from "./transfers/styles";
import { Badge } from "@/components/ui/badge";
import StateView from "@/components/StateView";
import DataList from "@/components/DataList";
import { toast } from "sonner";
import { humanizeError } from "@/lib/humanizeError";

interface Props {
    /** Restrict the list to a single project. Omit for the global view. */
    projectId?: string;
    /** Restrict further to a single host. */
    hostId?: string;
}

// Status-pill tone for each transfer status. canceled gets the
// "warning" tone so it visually separates from a hard failure.
const STATUS_TONES: Record<
    TransferStatus,
    "neutral" | "success" | "warning" | "danger" | "info"
> = {
    pending: "neutral",
    running: "info",
    done: "success",
    failed: "danger",
    canceled: "warning",
};

const TERMINAL: ReadonlySet<TransferStatus> = new Set([
    "done",
    "failed",
    "canceled",
]);

// Number of visible columns in <thead>. Detail / inline-error rows
// span all of them via colSpan so the layout stays aligned.
const VISIBLE_COLUMNS = 7;

function formatPaths(paths: string[]): string {
    if (paths.length === 0) return "";
    if (paths.length === 1) return paths[0];
    return `${paths[0]} (+${paths.length - 1} more)`;
}

/**
 * TransferTaskList renders the file_transfers list as a dense table.
 * Today this only powers the global /transfers nav route — the
 * per-host tab in HostView was removed because it duplicated the
 * always-on TransfersDrawer. Subscribes to /notify so the table
 * re-renders as transfers progress + finish + get cancelled.
 *
 * Columns: chevron · Path (with direction icon) · Progress · Size
 * (stacked: size / speed / compression) · Time (relative duration,
 * absolute timestamp on title=) · Status · Actions.
 *
 * Click a row to expand a detail panel with host alias, raw byte
 * counts (source + wire), full ISO timestamps, format, full path
 * list, and the error message in full. The data is the same shape
 * the drawer surfaces; the table is the audit-log view, the drawer
 * is the live "what's happening *now*" view.
 *
 * Operators see a row's error_message on a dedicated red sub-line
 * underneath the row without having to expand — failed transfers
 * shouldn't need an extra click to diagnose.
 */
export default function TransferTaskList({ projectId, hostId }: Props) {
    const store = useMemo(
        () => createTransfersStore({ projectId, hostId }),
        [projectId, hostId],
    );
    const [rows, setRows] = useState<TransferItem[]>(() => store.snapshot());
    const [loaded, setLoaded] = useState(false);
    const [loadingMore, setLoadingMore] = useState(false);
    const [loadError, setLoadError] = useState<unknown>(null);
    const [hostsByID, setHostsByID] = useState<Record<string, Host>>({});
    // Set of transfer ids currently expanded into the detail row.
    const [expanded, setExpanded] = useState<Set<string>>(() => new Set());

    useEffect(() => {
        let cancelled = false;
        store.load().then(
            () => {
                if (!cancelled) setLoaded(true);
            },
            (err) => {
                if (!cancelled) setLoadError(err);
            },
        );
        const unsub = store.subscribe(setRows);
        return () => {
            cancelled = true;
            unsub();
            store.dispose();
        };
    }, [store]);

    // Resolve host_id → primary alias / hostname so the expanded
    // row + the path tooltip stay human-readable. Cached at mount;
    // the project's host list changes slowly enough that a one-shot
    // fetch is fine. Failures fall back silently to the raw id.
    useEffect(() => {
        if (!projectId) return;
        let cancelled = false;
        listHosts(projectId)
            .then((list) => {
                if (cancelled) return;
                const byID: Record<string, Host> = {};
                for (const h of list) byID[h.id] = h;
                setHostsByID(byID);
            })
            .catch(() => {});
        return () => {
            cancelled = true;
        };
    }, [projectId]);

    // Tick once a second so the Time cell for in-flight rows updates
    // live. We re-render the whole table — fine for the dozens-of-rows
    // case the page surfaces.
    const [tickNow, setTickNow] = useState(() => new Date());
    useEffect(() => {
        const id = window.setInterval(() => setTickNow(new Date()), 1000);
        return () => window.clearInterval(id);
    }, []);

    function hostLabel(it: TransferItem): string {
        const h = hostsByID[it.host_id];
        if (!h) return it.host_id ? `${it.host_id.slice(0, 8)}…` : "—";
        return h.primary_alias || h.hostname || `${h.id.slice(0, 8)}…`;
    }

    async function onCancel(it: TransferItem) {
        try {
            await cancelTransfer({
                projectId: it.project_id,
                transferId: it.id,
            });
        } catch (err) {
            toast.error(`Could not cancel: ${humanizeError(err)}`);
        }
    }

    function toggleExpanded(id: string) {
        setExpanded((prev) => {
            const next = new Set(prev);
            if (next.has(id)) next.delete(id);
            else next.add(id);
            return next;
        });
    }

    if (!loaded && rows.length === 0) {
        return <StateView state="loading" what="transfers" error={loadError} />;
    }
    if (loaded && rows.length === 0) {
        return (
            <StateView state="empty"
                title="No transfers yet"
                description="Downloads and uploads from the file browser appear here."
            />
        );
    }

    return (
        <div style={{ overflowX: "auto" }}>
            <table style={tableStyle}>
                <thead>
                    <tr>
                        <th style={thChevronStyle} aria-label="" />
                        <th style={thStyle}>Path</th>
                        <th style={thStyle}>Progress</th>
                        <th style={thNumStyle}>Size</th>
                        <th style={thNumStyle}>Time</th>
                        <th style={thStyle}>Status</th>
                        <th style={thStyle}>Actions</th>
                    </tr>
                </thead>
                <tbody>
                    {rows.map((it) => (
                        <Fragment key={it.id}>
                            <Row
                                it={it}
                                expanded={expanded.has(it.id)}
                                tickNow={tickNow}
                                onToggle={() => toggleExpanded(it.id)}
                                onCancel={() => onCancel(it)}
                            />
                            {it.error_message ? (
                                <tr
                                    style={inlineErrorRowStyle}
                                    data-testid="transfer-error-inline"
                                >
                                    <td colSpan={VISIBLE_COLUMNS} style={inlineErrorCellStyle}>
                                        {it.error_message}
                                    </td>
                                </tr>
                            ) : null}
                            {expanded.has(it.id) ? (
                                <DetailRow it={it} hostLabel={hostLabel(it)} />
                            ) : null}
                        </Fragment>
                    ))}
                </tbody>
            </table>
            {store.hasMore() && (
                <LoadMoreButton
                    loading={loadingMore}
                    onClick={() => {
                        setLoadingMore(true);
                        store
                            .loadMore()
                            .catch((err) => setLoadError(err))
                            .finally(() => setLoadingMore(false));
                    }}
                />
            )}
        </div>
    );
}

interface RowProps {
    it: TransferItem;
    expanded: boolean;
    tickNow: Date;
    onToggle: () => void;
    onCancel: () => void;
}

function Row({ it, expanded, tickNow, onToggle, onCancel }: RowProps) {
    const directionTone = transferDirectionTone(it);
    const directionColor =
        directionTone === "info" ? palette.info : palette.success;
    const DirectionIcon =
        it.direction === "upload" ? ArrowUpFromLine : ArrowDownToLine;
    const isCompressed =
        it.wire_bytes > 0 && it.wire_bytes !== it.bytes_transferred;
    const speedText = formatBytesPerSec(transferAverageSpeed(it, tickNow));
    const ratioText = formatCompressionRatio(transferCompressionRatio(it));
    const subParts: string[] = [];
    if (speedText !== "—") subParts.push(speedText);
    if (isCompressed && ratioText !== "—") subParts.push(ratioText);
    const startedAbs = new Date(it.started_at).toISOString();

    return (
        <tr
            style={expanded ? trExpandedStyle : trStyle}
            data-testid="transfer-row"
            aria-expanded={expanded}
            onClick={onToggle}
        >
            <td style={tdChevronStyle} aria-hidden>
                <ChevronRight
                    className="size-3.5"
                    style={{
                        transform: expanded ? "rotate(90deg)" : "rotate(0deg)",
                        transition: "transform 120ms ease-out",
                        color: palette.textMuted,
                    }}
                />
            </td>
            <td style={tdPathStyle} title={it.paths.join("\n")}>
                <span style={pathInnerStyle}>
                    <DirectionIcon
                        className="size-3.5"
                        data-testid="transfer-direction-icon"
                        data-direction-tone={directionTone}
                        style={{ color: directionColor, flexShrink: 0 }}
                    />
                    <span style={pathTextStyle}>{formatPaths(it.paths)}</span>
                </span>
            </td>
            <td style={tdStyle}>
                <ProgressBar pct={transferProgressPct(it)} status={it.status} />
            </td>
            <td
                style={tdNumStyle}
                data-testid="transfer-size-cell"
            >
                <div style={sizeMainStyle}>{transferDisplaySize(it)}</div>
                {subParts.length > 0 ? (
                    <div style={sizeSubStyle}>{subParts.join(" · ")}</div>
                ) : null}
            </td>
            <td
                style={tdNumStyle}
                data-testid="transfer-time-cell"
                title={startedAbs}
            >
                {transferElapsed(it, tickNow)}
            </td>
            <td style={tdStyle}>
                <Badge tone={STATUS_TONES[it.status]}>{it.status}</Badge>
            </td>
            <td style={tdStyle}>
                {!TERMINAL.has(it.status) ? (
                    <Button
                        size="sm"
                        variant="outline"
                        onClick={(e) => {
                            // Stop the row's onClick from also toggling the
                            // detail row — Cancel and expand are separate
                            // affordances on the same surface.
                            e.stopPropagation();
                            onCancel();
                        }}
                    >
                        Cancel
                    </Button>
                ) : null}
            </td>
        </tr>
    );
}

function DetailRow({
    it,
    hostLabel,
}: {
    it: TransferItem;
    hostLabel: string;
}) {
    const finishedAbs = it.finished_at
        ? new Date(it.finished_at).toISOString()
        : "—";
    return (
        <tr style={detailRowStyle} data-testid="transfer-detail-row">
            <td colSpan={VISIBLE_COLUMNS} style={detailCellStyle}>
                <DataList
                    items={[
                        { label: "Host", value: `${hostLabel} · ${it.host_id}` },
                        { label: "Format", value: it.format || "—" },
                        { label: "Direction", value: it.direction },
                        { label: "Kind", value: it.kind },
                        { label: "Started", value: new Date(it.started_at).toISOString() },
                        { label: "Finished", value: finishedAbs },
                        { label: "Source bytes", value: String(it.bytes_transferred) },
                        { label: "Wire bytes", value: String(it.wire_bytes) },
                        { label: "Total bytes", value: it.total_bytes > 0 ? String(it.total_bytes) : "unknown" },
                        ...(it.paths.length > 1
                            ? [{ label: "Paths", value: <span className="whitespace-pre-wrap">{it.paths.join("\n")}</span> }]
                            : []),
                        ...(it.error_message
                            ? [{ label: "Error", value: <span className="text-danger">{it.error_message}</span> }]
                            : []),
                    ]}
                />
            </td>
        </tr>
    );
}


interface ProgressBarProps {
    pct: number | null;
    status: TransferStatus;
}

function ProgressBar({ pct, status }: ProgressBarProps) {
    const fill =
        status === "failed"
            ? palette.danger
            : status === "canceled"
                ? palette.warning
                : status === "done"
                    ? palette.success
                    : palette.info;
    const indeterminate = pct === null;
    return (
        <div
            style={progressWrapperStyle}
            data-testid="transfer-progress-bar"
            data-progress={indeterminate ? "indeterminate" : String(pct)}
        >
            <div style={progressTrackStyle}>
                {indeterminate ? (
                    <div
                        className="transfers-indeterminate"
                        style={{
                            position: "absolute",
                            top: 0,
                            bottom: 0,
                            width: "30%",
                            background: fill,
                            borderRadius: radius.pill,
                        }}
                    />
                ) : (
                    <div
                        style={{
                            width: `${pct}%`,
                            height: "100%",
                            background: fill,
                            borderRadius: radius.pill,
                            transition: "width 200ms ease-out",
                        }}
                    />
                )}
            </div>
            <span style={progressLabelStyle}>{indeterminate ? "…" : `${pct}%`}</span>
        </div>
    );
}

