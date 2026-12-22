import { Download, Pencil, Play, Trash2 } from "lucide-react";
import type { ReactNode } from "react";

import type { FilterLook, FilterValues, ServerColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import RelativeTime from "@/components/RelativeTime";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import type { TerminalRecording } from "@/lib/api";
import { formatBytes } from "@/lib/format";
import { hostName } from "@/lib/hostName";

import { STATUS_TONE, formatDuration } from "./format";

export const RECORDING_FILTERS = ["status", "host_id"] as const;

const secondary = "text-text-secondary";

type Act = (rec: TerminalRecording) => void;

/** The columns of the recording table, with what its buttons do. */
export const recordingColumns = ({
    host,
    onPreview,
    onDownload,
    onRename,
    onDelete,
}: {
    host: FilterLook & FilterValues;
    onPreview: Act;
    onDownload: Act;
    onRename: Act;
    onDelete: Act;
}): ServerColumn<TerminalRecording>[] => [
    {
        id: "title",
        header: "Recording",
        primary: true,
        cell: (rec) => (
            <span className="block max-w-80 truncate font-medium text-text-primary">
                {rec.title || rec.shell || "Terminal session"}
            </span>
        ),
    },
    {
        id: "status",
        header: "Status",
        phone: "beside",
        cell: (rec) => <Badge tone={STATUS_TONE[rec.status] ?? "neutral"}>{rec.status}</Badge>,
        filter: { single: true, options: ["completed", "recording", "failed"].map((value) => ({ value })) },
    },
    {
        id: "host_id",
        header: "Host",
        phone: "left",
        cell: (rec) => hostName({ primary_alias: rec.host_alias, hostname: rec.host_hostname, id: rec.host_id }),
        filter: host,
    },
    { id: "operator", header: "Operator", className: secondary, cell: (rec) => rec.username || "—" },
    {
        id: "started_at",
        header: "Started",
        sort: true,
        phone: "right",
        className: secondary,
        cell: (rec) => <RelativeTime value={rec.started_at} />,
    },
    {
        id: "duration",
        header: "Duration",
        sort: true,
        className: secondary,
        cell: (rec) => formatDuration(rec.duration_ms),
    },
    { id: "size", header: "Size", sort: true, className: secondary, cell: (rec) => formatBytes(rec.size_bytes) },
    { id: "shell", header: "Shell", hidden: true, className: secondary, cell: (rec) => <Mono>{rec.shell || "—"}</Mono> },
    {
        id: "actions",
        header: "Actions",
        actions: true,
        phone: "below",
        cell: (rec) => {
            const live = rec.status === "recording";
            return (
                <span className="flex items-center gap-1 md:justify-end">
                    <Button size="sm" variant="outline" disabled={live} onClick={() => onPreview(rec)}>
                        <Play /> Preview
                    </Button>
                    <IconButton label="Rename" icon={<Pencil />} onClick={() => onRename(rec)} />
                    <IconButton label="Download" icon={<Download />} disabled={live} onClick={() => onDownload(rec)} />
                    <IconButton label="Delete" icon={<Trash2 />} onClick={() => onDelete(rec)} />
                </span>
            );
        },
    },
];

function IconButton({
    label,
    icon,
    ...button
}: {
    label: string;
    icon: ReactNode;
    disabled?: boolean;
    onClick: () => void;
}) {
    return (
        <Button size="icon-sm" variant="ghost" aria-label={label} title={label} {...button}>
            {icon}
        </Button>
    );
}
