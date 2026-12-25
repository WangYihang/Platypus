import { ArrowDownToLine, ArrowUpFromLine } from "lucide-react";

import { font, palette, radius, space } from "@/layout/theme";
import { reasonText } from "@/lib/detailText";
import {
    TERMINAL_STATUSES,
    formatCompressionRatio,
    transferCompressionRatio,
    transferDirectionTone,
    transferDisplaySize,
    transferProgressPct,
    type TransferItem,
} from "@/lib/transfers";
import { TransferActions, TransferBadge, TransferNow } from "./TransferControls";
import { locale, t } from "@/i18n";

function formatPaths(paths: string[]): string {
    const [path = "", ...more] = paths;
    return more.length > 0 ? t("transfers:morePaths", { path, n: more.length }) : path;
}

/** One line of the list that TransfersDrawer shows. */
export default function TransferRow({ item }: { item: TransferItem }) {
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
                <TransferBadge it={item} />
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
            <div className="flex justify-between gap-2 text-xs text-text-muted max-md:flex-col">
                <span className="flex flex-col tabular-nums" data-testid="transfers-drawer-stats">
                    <span>
                        {transferDisplaySize(item)}
                        {pct !== null ? ` · ${pct}%` : ""}
                        {compression !== "—" ? ` · ${compression}` : ""}
                    </span>
                    <TransferNow it={item} />
                </span>
                <span className="flex flex-col items-end gap-1 max-md:flex-row max-md:items-center max-md:justify-end max-md:gap-3">
                    {TERMINAL_STATUSES.has(item.status) && (
                        <span>{new Date(item.started_at).toLocaleTimeString(locale())}</span>
                    )}
                    <TransferActions it={item} />
                </span>
            </div>
            {item.error_message ? (
                <span
                    style={{
                        fontSize: font.size.xs,
                        color: palette.danger,
                        wordBreak: "break-word",
                    }}
                >
                    {reasonText(item.error_message)}
                </span>
            ) : null}
        </div>
    );
}
