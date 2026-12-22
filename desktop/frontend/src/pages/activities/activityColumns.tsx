import type { ServerColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import RelativeTime from "@/components/RelativeTime";
import { Badge } from "@/components/ui/badge";
import type { ActivityItem } from "@/lib/api";

import CoalescedBadge from "./CoalescedBadge";
import ActorName from "./ActorName";
import { CATEGORY_OPTIONS, OUTCOME_TONE, formatDuration } from "./format";

// The filters of the event table, each a column of it.
export const ACTIVITY_FILTERS = ["within", "category", "actor", "source", "outcome", "scope", "token"] as const;

const secondary = "text-text-secondary";

/** The columns of the event table; me is who is logged in, tokenID and
 *  tokenName the access token a link filters by. */
export const activityColumns = (me?: string, tokenID?: string, tokenName?: string): ServerColumn<ActivityItem>[] => [
    {
        id: "action",
        header: "Action",
        primary: true,
        cell: (it) => <Mono>{it.action}</Mono>,
    },
    {
        id: "within",
        header: "When",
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
                { value: "24h", label: "Last 24 hours" },
                { value: "7d", label: "Last 7 days" },
                { value: "30d", label: "Last 30 days" },
            ],
        },
    },
    {
        id: "actor",
        header: "Actor",
        phone: "left",
        cell: (it) => <ActorName item={it} />,
        filter: { single: true, text: "User name or ID", options: me ? [{ value: me, label: `${me} (you)` }] : [] },
    },
    {
        id: "category",
        header: "Category",
        className: secondary,
        cell: (it) => it.category,
        filter: { options: CATEGORY_OPTIONS.map((value) => ({ value })) },
    },
    {
        id: "target",
        header: "Target",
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
        header: "Outcome",
        phone: "beside",
        cell: (it) => <Badge tone={OUTCOME_TONE[it.outcome] ?? "neutral"}>{it.outcome}</Badge>,
        filter: { single: true, options: ["success", "denied", "error"].map((value) => ({ value })) },
    },
    {
        id: "duration",
        header: "Duration",
        className: secondary,
        cell: (it) => (typeof it.duration_ms === "number" ? formatDuration(it.duration_ms) : "—"),
    },
    {
        id: "ip",
        header: "IP address",
        className: secondary,
        cell: (it) => <Mono>{it.actor_ip || "—"}</Mono>,
    },
    {
        id: "source",
        header: "Source",
        hidden: true,
        className: secondary,
        cell: (it) => it.actor_type,
        filter: {
            more: true,
            options: [
                { value: "human", label: "Users and their tokens" },
                { value: "agent", label: "Agents" },
                { value: "system", label: "Server" },
            ],
        },
    },
    {
        id: "scope",
        header: "Scope",
        hidden: true,
        className: secondary,
        cell: (it) => (it.project_id ? "Project" : "Server"),
        filter: { more: true, single: true, options: [{ value: "all", label: "With server-wide events" }] },
    },
    {
        id: "token",
        header: "Token",
        hidden: true,
        className: secondary,
        cell: (it) => <Mono>{it.actor_token_id || "—"}</Mono>,
        filter: tokenID
            ? { more: true, single: true, options: [{ value: tokenID, label: tokenName ?? tokenID }] }
            : undefined,
    },
];
