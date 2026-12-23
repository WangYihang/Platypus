import type { ServerColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import RelativeTime from "@/components/RelativeTime";
import { Badge } from "@/components/ui/badge";
import type { ActivityItem } from "@/lib/api";

import CoalescedBadge from "./CoalescedBadge";
import ActorName from "./ActorName";
import { CATEGORY_OPTIONS, OUTCOME_TONE, formatDuration } from "./format";
import { type T, word } from "@/i18n";

// The filters of the event table, each a column of it.
export const ACTIVITY_FILTERS = ["within", "category", "actor", "source", "outcome", "scope", "token"] as const;

const secondary = "text-text-secondary";

/** The columns of the event table; me is who is logged in, tokenID and
 *  tokenName the access token a link filters by. */
export const activityColumns = (t: T, me?: string, tokenID?: string, tokenName?: string): ServerColumn<ActivityItem>[] => [
    {
        id: "action",
        header: t("activities:column.action"),
        primary: true,
        cell: (it) => <Mono>{it.action}</Mono>,
    },
    {
        id: "within",
        header: t("activities:column.when"),
        phone: "right",
        className: secondary,
        cell: (it) => (
            <span className="flex flex-col">
                <RelativeTime value={it.at} />
                <CoalescedBadge item={it} />
            </span>
        ),
        filter: {
            single: true,
            options: [
                { value: "24h", label: t("activities:within.24h") },
                { value: "7d", label: t("activities:within.7d") },
                { value: "30d", label: t("activities:within.30d") },
            ],
        },
    },
    {
        id: "actor",
        header: t("activities:column.actor"),
        phone: "left",
        cell: (it) => <ActorName item={it} />,
        filter: { single: true, text: t("activities:actorText"), options: me ? [{ value: me, label: t("activities:you", { name: me }) }] : [] },
    },
    {
        id: "category",
        header: t("activities:column.category"),
        className: secondary,
        cell: (it) => word("activities:category", it.category),
        filter: { options: CATEGORY_OPTIONS.map((value) => ({ value, label: word("activities:category", value) })) },
    },
    {
        id: "target",
        header: t("activities:column.target"),
        phone: "below",
        cell: (it) => {
            const label = it.target_label || it.target_id;
            return (
                <span className="block max-w-80 truncate" title={label}>
                    <Mono>{label || "—"}</Mono>
                </span>
            );
        },
    },
    {
        id: "outcome",
        header: t("activities:column.outcome"),
        phone: "beside",
        cell: (it) => <Badge tone={OUTCOME_TONE[it.outcome] ?? "neutral"}>{word("activities:outcome", it.outcome)}</Badge>,
        filter: { single: true, options: ["success", "denied", "error"].map((value) => ({ value, label: word("activities:outcome", value) })) },
    },
    {
        id: "duration",
        header: t("activities:column.duration"),
        className: secondary,
        cell: (it) => (typeof it.duration_ms === "number" ? formatDuration(it.duration_ms) : "—"),
    },
    {
        id: "ip",
        header: t("activities:column.ip"),
        className: secondary,
        cell: (it) => <Mono>{it.actor_ip || "—"}</Mono>,
    },
    {
        id: "source",
        header: t("activities:column.source"),
        hidden: true,
        className: secondary,
        cell: (it) => word("activities:actorType", it.actor_type),
        filter: {
            more: true,
            options: [
                { value: "human", label: t("activities:source.human") },
                { value: "agent", label: t("activities:source.agent") },
                { value: "system", label: t("activities:source.system") },
            ],
        },
    },
    {
        id: "scope",
        header: t("activities:column.scope"),
        hidden: true,
        className: secondary,
        cell: (it) => t(it.project_id ? "activities:column.project" : "activities:source.system"),
        filter: { more: true, single: true, options: [{ value: "all", label: t("activities:withServer") }] },
    },
    {
        id: "token",
        header: t("activities:column.token"),
        hidden: true,
        className: secondary,
        cell: (it) => <Mono>{it.actor_token_id || "—"}</Mono>,
        filter: tokenID
            ? { more: true, single: true, options: [{ value: tokenID, label: tokenName ?? tokenID }] }
            : undefined,
    },
];
