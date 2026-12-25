import { ArrowDownToLine, ArrowUpFromLine } from "lucide-react";

import type { FilterLook, FilterValues, ServerColumn } from "@/components/DataTable";
import RelativeTime from "@/components/RelativeTime";
import { TransferActions, TransferBadge, TransferNow } from "@/components/TransferControls";
import { cn } from "@/lib/cn";
import { reasonText } from "@/lib/detailText";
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
import { type T, useT } from "@/i18n";

export const TRANSFER_FILTERS = ["status", "direction", "host_id"] as const;

const secondary = "text-text-secondary";

const STATUSES: TransferStatus[] = ["pending", "running", "done", "failed", "canceled"];
const BAR: Partial<Record<TransferStatus, string>> = {
    done: "bg-success",
    failed: "bg-danger",
    canceled: "bg-warning",
};

const running = (it: TransferItem) => !TERMINAL_STATUSES.has(it.status);

/** The columns of the transfer table. */
export const transferColumns = (t: T, host: FilterLook & FilterValues): ServerColumn<TransferItem>[] => [
    {
        id: "path",
        header: t("transfers:column.path"),
        primary: true,
        cell: (it) => <Path it={it} />,
    },
    {
        id: "status",
        header: t("common:column.status"),
        phone: "beside",
        cell: (it) => <TransferBadge it={it} />,
        filter: { single: true, options: STATUSES.map((value) => ({ value, label: t(`transfers:status.${value}`) })) },
    },
    {
        id: "host_id",
        header: t("common:column.host"),
        phone: "left",
        cell: (it) => hostName({ hostname: it.host_name, id: it.host_id }),
        filter: host,
    },
    { id: "progress", header: t("common:column.progress"), phone: "below", cell: (it) => <Progress it={it} /> },
    { id: "size", header: t("common:column.size"), className: secondary, cell: (it) => <Size it={it} /> },
    { id: "took", header: t("common:column.took"), className: secondary, cell: (it) => <Took it={it} /> },
    {
        id: "started_at",
        header: t("common:column.started"),
        phone: "right",
        className: secondary,
        cell: (it) => <RelativeTime value={it.started_at} />,
    },
    {
        id: "direction",
        header: t("transfers:column.direction"),
        hidden: true,
        className: secondary,
        cell: (it) => t(`transfers:direction.${it.direction}`),
        filter: {
            single: true,
            options: [
                { value: "download", label: t("transfers:downloads") },
                { value: "upload", label: t("transfers:uploads") },
            ],
        },
    },
    {
        id: "actions",
        header: t("common:column.actions"),
        actions: true,
        phone: "below",
        cell: (it) => <TransferActions it={it} />,
    },
];

function Path({ it }: { it: TransferItem }) {
    const t = useT();
    const Icon = it.direction === "upload" ? ArrowUpFromLine : ArrowDownToLine;
    const more = it.paths.length - 1;
    return (
        <span className="grid max-w-100" title={it.paths.join("\n")}>
            <span className="flex items-center gap-2">
                <Icon
                    role="img"
                    aria-label={t(`transfers:direction.${it.direction}`)}
                    className={cn("size-3.5 shrink-0", transferDirectionTone(it) === "info" ? "text-info" : "text-success")}
                />
                <span className="truncate font-mono text-xs text-text-primary">
                    {it.paths[0]}
                    {more > 0 && t("transfers:more", { n: more })}
                </span>
            </span>
            {it.error_message && <span className="truncate text-xs text-danger">{reasonText(it.error_message)}</span>}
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
    const t = useT();
    const pct = transferProgressPct(it);
    const bar = cn("h-full rounded-full", BAR[it.status] ?? "bg-info");
    return (
        // As wide as the longest pace, so that the table keeps its shape.
        <span className="grid min-w-44 text-xs text-text-secondary tabular-nums">
            <span className="flex items-center gap-2">
                <span
                    role="progressbar"
                    aria-label={t("common:column.progress")}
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
            <TransferNow it={it} />
        </span>
    );
}
