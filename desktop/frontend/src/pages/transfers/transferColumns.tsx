import { ArrowDownToLine, ArrowUpFromLine } from "lucide-react";

import type { FilterLook, FilterValues, ServerColumn } from "@/components/DataTable";
import RelativeTime from "@/components/RelativeTime";
import TransferPace from "@/components/TransferPace";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/cn";
import { hostName } from "@/lib/hostName";
import {
    TERMINAL_STATUSES,
    type TransferItem,
    type TransferStatus,
    formatCompressionRatio,
    transferCompressionRatio,
    transferDirectionTone,
    transferDisplaySize,
    transferElapsed,
    transferProgressPct,
} from "@/lib/transfers";
import { useNow } from "@/lib/useNow";

export const TRANSFER_FILTERS = ["status", "direction", "host_id"] as const;

const secondary = "text-text-secondary";

// canceled is "warning", so that it looks different from a failure.
const STATUS_TONES: Record<TransferStatus, "neutral" | "success" | "warning" | "danger" | "info"> = {
    pending: "neutral",
    running: "info",
    done: "success",
    failed: "danger",
    canceled: "warning",
};
const BAR: Partial<Record<TransferStatus, string>> = {
    done: "bg-success",
    failed: "bg-danger",
    canceled: "bg-warning",
};

const running = (it: TransferItem) => !TERMINAL_STATUSES.has(it.status);

/** The columns of the transfer table; onCancel stops one in flight. */
export const transferColumns = (
    host: FilterLook & FilterValues,
    onCancel: (it: TransferItem) => void,
): ServerColumn<TransferItem>[] => [
    {
        id: "path",
        header: "Path",
        primary: true,
        cell: (it) => <Path it={it} />,
    },
    {
        id: "status",
        header: "Status",
        phone: "beside",
        cell: (it) => <Badge tone={STATUS_TONES[it.status]}>{it.status}</Badge>,
        filter: { single: true, options: Object.keys(STATUS_TONES).map((value) => ({ value })) },
    },
    {
        id: "host_id",
        header: "Host",
        phone: "left",
        cell: (it) => hostName({ hostname: it.host_name, id: it.host_id }),
        filter: host,
    },
    { id: "progress", header: "Progress", phone: "below", cell: (it) => <Progress it={it} /> },
    { id: "size", header: "Size", className: secondary, cell: (it) => <Size it={it} /> },
    { id: "took", header: "Took", className: secondary, cell: (it) => <Took it={it} /> },
    {
        id: "started_at",
        header: "Started",
        phone: "right",
        className: secondary,
        cell: (it) => <RelativeTime value={it.started_at} />,
    },
    {
        id: "direction",
        header: "Direction",
        hidden: true,
        className: secondary,
        cell: (it) => it.direction,
        filter: {
            single: true,
            options: [
                { value: "download", label: "Downloads" },
                { value: "upload", label: "Uploads" },
            ],
        },
    },
    {
        id: "actions",
        header: "Actions",
        actions: true,
        phone: "below",
        cell: (it) =>
            running(it) && (
                <Button size="sm" variant="outline" onClick={() => onCancel(it)}>
                    Cancel
                </Button>
            ),
    },
];

function Path({ it }: { it: TransferItem }) {
    const Icon = it.direction === "upload" ? ArrowUpFromLine : ArrowDownToLine;
    const more = it.paths.length - 1;
    return (
        <span className="grid max-w-100" title={it.paths.join("\n")}>
            <span className="flex items-center gap-2">
                <Icon
                    role="img"
                    aria-label={it.direction}
                    className={cn("size-3.5 shrink-0", transferDirectionTone(it) === "info" ? "text-info" : "text-success")}
                />
                <span className="truncate font-mono text-xs text-text-primary">
                    {it.paths[0]}
                    {more > 0 && ` (+${more} more)`}
                </span>
            </span>
            {it.error_message && <span className="truncate text-xs text-danger">{it.error_message}</span>}
        </span>
    );
}

function Size({ it }: { it: TransferItem }) {
    const ratio = formatCompressionRatio(transferCompressionRatio(it));
    return (
        <span className="flex flex-col tabular-nums">
            {transferDisplaySize(it)}
            {ratio !== "—" && <span className="text-xs text-text-muted">{ratio}</span>}
        </span>
    );
}

// Took follows the clock while the transfer runs.
function Took({ it }: { it: TransferItem }) {
    return <span className="tabular-nums">{transferElapsed(it, useNow(running(it)))}</span>;
}

function Progress({ it }: { it: TransferItem }) {
    const pct = transferProgressPct(it);
    const bar = cn("h-full rounded-full", BAR[it.status] ?? "bg-info");
    return (
        // As wide as the longest pace, so that the table keeps its shape.
        <span className="grid min-w-44 text-xs text-text-secondary tabular-nums">
            <span className="flex items-center gap-2">
                <span
                    role="progressbar"
                    aria-label="Progress"
                    aria-valuenow={pct ?? undefined}
                    className="relative h-1.5 w-24 overflow-hidden rounded-full bg-muted"
                >
                    {pct === null ? (
                        <span className={cn("transfers-indeterminate absolute inset-y-0 w-1/3", bar)} />
                    ) : (
                        <span className={cn("block transition-[width]", bar)} style={{ width: `${pct}%` }} />
                    )}
                </span>
                {pct === null ? "…" : `${pct}%`}
            </span>
            <TransferPace it={it} />
        </span>
    );
}
