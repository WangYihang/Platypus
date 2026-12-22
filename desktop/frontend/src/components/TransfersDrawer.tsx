import { ReactNode, createContext, useContext, useEffect, useMemo, useState } from "react";
import { ArrowDownToLine, ArrowUpFromLine } from "lucide-react";

import { font, palette, radius, space } from "../layout/theme";
import { getSession, onSessionChange } from "../lib/auth";
import {
    type ThroughputSample,
    cancelTransfer,
    computeInstantaneousRate,
    createTransfersStore,
    formatBytesPerSec,
    formatCompressionRatio,
    pruneSamplesOlderThan,
    transferAverageSpeed,
    transferCompressionRatio,
    transferDirectionTone,
    transferDisplaySize,
    transferProgressPct,
    type TransferItem,
    type TransferStatus,
} from "../lib/transfers";
import { Button } from "./ui/button";
import { Badge } from "@/components/ui/badge";

// TransfersDrawerContext is a tiny app-level toggle for the right-side
// transfers drawer, so the Files toolbar and the status bar can both open
// it.
interface TransfersDrawerContextValue {
    // Whether the caller may see transfers.
    allowed: boolean;
    open: boolean;
    setOpen: (v: boolean) => void;
    rows: TransferItem[];
    activeCount: number;
}

const TransfersDrawerContext = createContext<TransfersDrawerContextValue | null>(null);

export function TransfersDrawerProvider({
    projectID,
    allowed = true,
    children,
}: {
    projectID?: string;
    allowed?: boolean;
    children: ReactNode;
}) {
    const [open, setOpen] = useState(false);
    const [rows, setRows] = useState<TransferItem[]>([]);
    const [sessionToken, setSessionToken] = useState<string | null>(
        () => getSession()?.sessionToken ?? null,
    );

    useEffect(() => {
        return onSessionChange(() => {
            setSessionToken(getSession()?.sessionToken ?? null);
        });
    }, []);

    // Re-create the store on login/logout so we don't keep a stale
    // auth header bound. A server admin sees the transfers of every
    // project; the others may only ask for those of the one they are in.
    const everywhere = getSession()?.user.role === "admin";
    const scope = everywhere ? "" : projectID;
    const store = useMemo(
        () => (allowed && sessionToken && scope !== undefined ? createTransfersStore({ projectId: scope || undefined }) : null),
        [allowed, sessionToken, scope],
    );

    useEffect(() => {
        if (!store) {
            // Synchronising with an external transfers store, subscribed to below.
            // oxlint-disable-next-line react/set-state-in-effect
            setRows([]);
            return;
        }
        let cancelled = false;
        store.load().catch(() => {
            // Surface failure quietly — the drawer renders an empty
            // state and the per-host transfers tab repeats the load.
        });
        const unsub = store.subscribe((next) => {
            if (cancelled) return;
            setRows(next);
        });
        return () => {
            cancelled = true;
            unsub();
            store.dispose();
        };
    }, [store]);

    const activeCount = rows.filter((r) => r.status === "running" || r.status === "pending").length;

    const value = useMemo<TransfersDrawerContextValue>(
        () => ({ allowed, open: open && allowed, setOpen, rows, activeCount }),
        [allowed, open, rows, activeCount],
    );
    return (
        <TransfersDrawerContext.Provider value={value}>
            {children}
        </TransfersDrawerContext.Provider>
    );
}

export function useTransfersDrawer(): TransfersDrawerContextValue {
    const ctx = useContext(TransfersDrawerContext);
    if (!ctx) {
        // Outside the provider (login screens, the projects landing
        // route) the drawer is meaningless. Returning a no-op shape
        // lets the button render conditionally without throwing.
        return { allowed: true, open: false, setOpen: () => {}, rows: [], activeCount: 0 };
    }
    return ctx;
}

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

function formatPaths(paths: string[]): string {
    if (paths.length === 0) return "";
    if (paths.length === 1) return paths[0];
    return `${paths[0]} (+${paths.length - 1} more)`;
}

// Short enough to follow a change, long enough not to jump on a stall.
const RATE_WINDOW_MS = 5_000;

// useTransferRate is the bytes per second of everything running, over the
// last few seconds.
function useTransferRate(rows: TransferItem[], active: boolean): number | null {
    const [samples, setSamples] = useState<ThroughputSample[]>([]);
    const bytes = rows.reduce((sum, r) => sum + r.bytes_transferred, 0);
    useEffect(() => {
        const ts = Date.now();
        // A rolling window over the store's updates; it starts again once
        // nothing runs.
        // oxlint-disable-next-line react/set-state-in-effect
        setSamples((prev) => (active ? pruneSamplesOlderThan([...prev, { ts, bytes }], ts, RATE_WINDOW_MS) : []));
    }, [bytes, active]);
    return computeInstantaneousRate(samples);
}

// TransfersButton opens the drawer from the status bar. It counts what
// runs, with its speed.
export function TransfersButton() {
    const { allowed, rows, activeCount, open, setOpen } = useTransfersDrawer();
    const rate = useTransferRate(rows, activeCount > 0);
    if (!allowed) return null;
    return (
        <Button
            variant="ghost"
            size="xs"
            data-testid="transfers-button"
            aria-expanded={open}
            onClick={() => setOpen(!open)}
            className="font-normal text-text-secondary"
        >
            <ArrowDownToLine className="size-3.5!" />
            {activeCount > 0 ? `${activeCount} transfer${activeCount === 1 ? "" : "s"}` : "Transfers"}
            {activeCount > 0 && rate !== null && (
                <span className="tabular-nums max-md:hidden">{formatBytesPerSec(rate)}</span>
            )}
        </Button>
    );
}

// TransfersDrawer is a right-anchored side panel that lists every
// transfer in the active workspace. It's a persistent surface in the
// shell — the operator opens it once, leaves it open, and watches
// progress while they continue working. Designed to slide over the
// outlet rather than push it: pushing would reflow every page on
// drawer open.
export function TransfersDrawer() {
    const { open, setOpen, rows } = useTransfersDrawer();
    if (!open) return null;
    return (
        <div
            data-testid="transfers-drawer"
            role="dialog"
            aria-label="File transfers"
            style={{
                position: "absolute",
                top: 0,
                right: 0,
                bottom: 0,
                width: 420,
                maxWidth: "90vw",
                background: palette.surface,
                borderLeft: `1px solid ${palette.border}`,
                display: "flex",
                flexDirection: "column",
                zIndex: 30,
                boxShadow: "var(--shadow-2xl)",
            }}
        >
            <div
                style={{
                    display: "flex",
                    alignItems: "center",
                    justifyContent: "space-between",
                    padding: `${space[3]} ${space[4]}`,
                    borderBottom: `1px solid ${palette.border}`,
                }}
            >
                <span
                    style={{
                        fontSize: font.size.sm,
                        fontWeight: 600,
                        color: palette.textPrimary,
                    }}
                >
                    Transfers
                </span>
                <Button
                    size="sm"
                    variant="ghost"
                    onClick={() => setOpen(false)}
                    aria-label="Close transfers drawer"
                >
                    Close
                </Button>
            </div>
            <div style={{ flex: 1, overflowY: "auto", padding: space[2] }}>
                {rows.length === 0 ? (
                    <div
                        style={{
                            padding: space[6],
                            color: palette.textMuted,
                            fontSize: font.size.xs,
                            textAlign: "center",
                        }}
                    >
                        No transfers yet. Downloads and uploads will appear here.
                    </div>
                ) : (
                    rows.map((it) => <TransferRow key={it.id} item={it} />)
                )}
            </div>
        </div>
    );
}

function TransferRow({ item }: { item: TransferItem }) {
    const Icon = item.direction === "download" ? ArrowDownToLine : ArrowUpFromLine;
    const pct = transferProgressPct(item);
    const fill =
        item.status === "failed"
            ? palette.danger
            : item.status === "canceled"
                ? palette.warning
                : item.status === "done"
                    ? palette.success
                    : palette.info;
    const indeterminate = pct === null;
    const speed = formatBytesPerSec(transferAverageSpeed(item));
    const compression = formatCompressionRatio(transferCompressionRatio(item));
    // Direction tone lights up the leading icon green for downloads
    // and blue for uploads — the only at-a-glance differentiator
    // between the two flows in the drawer.
    const directionTone = transferDirectionTone(item);
    const directionColor =
        directionTone === "info" ? palette.info : palette.success;
    return (
        <div
            data-testid="transfers-drawer-row"
            data-progress={indeterminate ? "indeterminate" : String(pct)}
            style={{
                padding: `${space[3]} ${space[3]}`,
                borderBottom: `1px solid ${palette.border}`,
                display: "flex",
                flexDirection: "column",
                gap: space[2],
            }}
        >
            <div
                style={{
                    display: "flex",
                    alignItems: "center",
                    gap: space[2],
                    fontSize: font.size.xs,
                    color: palette.textPrimary,
                }}
            >
                <Icon
                    className="size-3.5"
                    data-testid="transfers-direction-icon"
                    data-direction-tone={directionTone}
                    style={{ color: directionColor, flexShrink: 0 }}
                />
                <span
                    title={item.paths.join("\n")}
                    style={{
                        overflow: "hidden",
                        textOverflow: "ellipsis",
                        whiteSpace: "nowrap",
                        flex: 1,
                        minWidth: 0,
                    }}
                >
                    {formatPaths(item.paths)}
                </span>
                <Badge tone={STATUS_TONES[item.status]}>{item.status}</Badge>
            </div>
            <div
                style={{
                    position: "relative",
                    width: "100%",
                    height: 4,
                    background: palette.border,
                    borderRadius: radius.pill,
                    overflow: "hidden",
                }}
            >
                {indeterminate ? (
                    // Animated stripe segment slides across to indicate
                    // progress is happening but the total is unknown.
                    // Defined inline so we don't have to wire a new
                    // global @keyframes; the important contract is the
                    // data-progress attribute the test asserts on.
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
                            transition: "width 200ms ease-out",
                        }}
                    />
                )}
            </div>
            <div
                style={{
                    display: "flex",
                    justifyContent: "space-between",
                    fontSize: font.size.xs,
                    color: palette.textMuted,
                }}
            >
                <span data-testid="transfers-drawer-stats">
                    {transferDisplaySize(item)}
                    {pct !== null ? ` · ${pct}%` : ""}
                    {speed !== "—" ? ` · ${speed}` : ""}
                    {compression !== "—" ? ` · ${compression}` : ""}
                </span>
                {!TERMINAL.has(item.status) ? (
                    <Button
                        variant="ghost"
                        size="xs"
                        className="text-text-muted"
                        onClick={() =>
                            cancelTransfer({
                                projectId: item.project_id,
                                transferId: item.id,
                            }).catch(() => {})
                        }
                    >
                        Cancel
                    </Button>
                ) : (
                    <span>{new Date(item.started_at).toLocaleTimeString()}</span>
                )}
            </div>
            {item.error_message ? (
                <span
                    style={{
                        fontSize: font.size.xs,
                        color: palette.danger,
                        wordBreak: "break-word",
                    }}
                >
                    {item.error_message}
                </span>
            ) : null}
        </div>
    );
}
