import { Download, Keyboard, Pencil, Play, Trash2 } from "lucide-react";

import type { FilterLook, FilterValues, ServerColumn } from "@/components/DataTable";
import IconButton from "@/components/IconButton";
import Mono from "@/components/Mono";
import RelativeTime from "@/components/RelativeTime";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import type { TerminalRecording } from "@/lib/api";
import { formatBytes } from "@/lib/format";
import { hostName } from "@/lib/hostName";

import { STATUS_TONE, formatDuration } from "./format";
import { type T } from "@/i18n";
import { personName } from "@/lib/personName";

export const RECORDING_FILTERS = ["kind", "status", "host_id"] as const;

const secondary = "text-text-secondary";

type Act = (rec: TerminalRecording) => void;

/** The columns of the recording table, with what its buttons do. */
export const recordingColumns = (t: T, {
    host,
    onPreview,
    onDownload,
    onDownloadWithInput,
    onRename,
    onDelete,
}: {
    host: FilterLook & FilterValues;
    onPreview: Act;
    onDownload: Act;
    /** Only for who may read what was typed. */
    onDownloadWithInput?: Act;
    onRename: Act;
    onDelete: Act;
}): ServerColumn<TerminalRecording>[] => [
    {
        id: "title",
        header: t("recordings:column.recording"),
        primary: true,
        cell: (rec) => (
            <span className="block max-w-80 truncate font-medium text-text-primary">
                {rec.title || rec.shell || t("recordings:session")}
            </span>
        ),
    },
    {
        id: "kind",
        header: t("recordings:column.kind"),
        className: secondary,
        cell: (rec) => t(`recordings:kind.${rec.kind}`),
        filter: { single: true, options: (["terminal", "desktop"] as const).map((value) => ({ value, label: t(`recordings:kind.${value}`) })) },
    },
    {
        id: "status",
        header: t("common:column.status"),
        phone: "beside",
        cell: (rec) => <Badge tone={STATUS_TONE[rec.status] ?? "neutral"}>{t(`recordings:status.${rec.status}`)}</Badge>,
        filter: { single: true, options: (["completed", "recording", "failed"] as const).map((value) => ({ value, label: t(`recordings:status.${value}`) })) },
    },
    {
        id: "host_id",
        header: t("common:column.host"),
        phone: "left",
        cell: (rec) => hostName({ primary_alias: rec.host_alias, hostname: rec.host_hostname, id: rec.host_id }),
        filter: host,
    },
    { id: "operator", header: t("recordings:column.operator"), className: secondary, cell: (rec) => personName(t, rec.username, "—") },
    { id: "host_user", header: t("recordings:column.hostUser"), className: secondary, cell: (rec) => (rec.host_user ? <Mono>{rec.host_user}</Mono> : "—") },
    {
        id: "started_at",
        header: t("common:column.started"),
        sort: true,
        phone: "right",
        className: secondary,
        cell: (rec) => <RelativeTime value={rec.started_at} />,
    },
    {
        id: "duration",
        header: t("recordings:column.duration"),
        sort: true,
        className: secondary,
        cell: (rec) => formatDuration(rec.duration_ms),
    },
    { id: "size", header: t("common:column.size"), sort: true, className: secondary, cell: (rec) => formatBytes(rec.size_bytes) },
    { id: "shell", header: t("recordings:column.shell"), hidden: true, className: secondary, cell: (rec) => <Mono>{rec.shell || "—"}</Mono> },
    {
        id: "actions",
        header: t("common:column.actions"),
        actions: true,
        phone: "below",
        cell: (rec) => {
            const live = rec.status === "recording";
            return (
                <span className="flex items-center gap-1 md:justify-end">
                    <Button size="sm" variant="outline" disabled={live} onClick={() => onPreview(rec)}>
                        <Play /> {t("recordings:play")}
                    </Button>
                    <IconButton label={t("common:actions.rename")} icon={<Pencil />} onClick={() => onRename(rec)} />
                    {rec.kind === "terminal" && (
                        <IconButton label={t("common:actions.download")} icon={<Download />} disabled={live} onClick={() => onDownload(rec)} />
                    )}
                    {rec.kind === "terminal" && onDownloadWithInput && (
                        <IconButton label={t("recordings:downloadWithInput")} icon={<Keyboard />} disabled={live} onClick={() => onDownloadWithInput(rec)} />
                    )}
                    <IconButton label={t("common:actions.delete")} icon={<Trash2 />} onClick={() => onDelete(rec)} />
                </span>
            );
        },
    },
];
