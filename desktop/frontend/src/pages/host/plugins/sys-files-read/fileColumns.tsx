import Ago from "@/components/Ago";
import type { ServerColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import type { FileVersion } from "@/lib/api";
import { severityTone } from "@/lib/severity";

import { REVIEW, whatChanged } from "./fileStates";

type Column = ServerColumn<FileVersion>;
const secondary = "text-text-secondary";

const path: Column = {
    id: "path",
    header: "File",
    primary: true,
    cell: (v) => <span className="font-mono text-xs wrap-anywhere">{v.path}</span>,
};
const severity: Column = {
    id: "severity",
    header: "Severity",
    phone: "beside",
    cell: (v) => <Badge tone={severityTone(v.severity)}>{v.severity}</Badge>,
};
const what: Column = { id: "change", header: "Change", phone: "left", className: secondary, cell: whatChanged };
const review: Column = {
    id: "review",
    header: "Review",
    phone: "below",
    cell: (v) => <Badge tone={REVIEW[v.review]?.tone}>{REVIEW[v.review]?.label ?? v.review}</Badge>,
};
const seen: Column = {
    id: "seen",
    header: "Found",
    phone: "right",
    className: secondary,
    cell: (v) => <Ago at={new Date(v.seen_at_unix * 1000)} />,
};

export const CHANGE_COLUMNS: Column[] = [severity, path, what, review, seen];

export const FILE_COLUMNS: Column[] = [
    path,
    { ...what, id: "last", header: "Last change", cell: (v) => (v.change || v.state.type !== "missing" ? whatChanged(v) : "Does not exist") },
    review,
    { ...seen, header: "Since" },
];
