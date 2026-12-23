import Ago from "@/components/Ago";
import type { ServerColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import type { FileVersion } from "@/lib/api";
import { severityTone } from "@/lib/severity";

import { REVIEW_TONE, whatChanged } from "./fileStates";
import { type T, translated, word } from "@/i18n";

type Column = ServerColumn<FileVersion>;
const secondary = "text-text-secondary";

export const ReviewBadge = ({ review }: Pick<FileVersion, "review">) => (
    <Badge tone={REVIEW_TONE[review]}>{word("collected:integrity.reviews", review)}</Badge>
);

const pathColumn = (t: T): Column => ({
    id: "path",
    header: t("collected:facts.file"),
    primary: true,
    cell: (v) => <span className="font-mono text-xs wrap-anywhere">{v.path}</span>,
});
const severityColumn = (t: T): Column => ({
    id: "severity",
    header: t("collected:integrity.severity"),
    phone: "beside",
    cell: (v) => <Badge tone={severityTone(v.severity)}>{translated("security:severity", v.severity, v.severity)}</Badge>,
});
const whatColumn = (t: T): Column => ({
    id: "change",
    header: t("collected:integrity.change"),
    phone: "left",
    className: secondary,
    cell: whatChanged,
});
const reviewColumn = (t: T): Column => ({
    id: "review",
    header: t("collected:integrity.review"),
    phone: "below",
    cell: (v) => <ReviewBadge review={v.review} />,
});
const seenColumn = (t: T): Column => ({
    id: "seen",
    header: t("collected:integrity.found"),
    phone: "right",
    className: secondary,
    cell: (v) => <Ago at={new Date(v.seen_at_unix * 1000)} />,
});

export const changeColumns = (t: T): Column[] => [severityColumn(t), pathColumn(t), whatColumn(t), reviewColumn(t), seenColumn(t)];

export const fileColumns = (t: T): Column[] => [
    pathColumn(t),
    {
        ...whatColumn(t),
        id: "last",
        header: t("collected:integrity.lastChange"),
        cell: (v) => (v.change || v.state.type !== "missing" ? whatChanged(v) : t("collected:integrity.missing")),
    },
    reviewColumn(t),
    { ...seenColumn(t), header: t("collected:integrity.since") },
];
