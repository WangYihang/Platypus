import dayjs from "dayjs";
import { Activity, Bell, GitCompareArrows, History, LogIn, type LucideIcon, Plug, ShieldX, SquareTerminal } from "lucide-react";
import { type ReactNode, useMemo } from "react";
import { Link } from "react-router-dom";

import CheckboxLabel from "@/components/CheckboxLabel";
import DataTable, { type ServerColumn } from "@/components/DataTable";
import DayField from "@/components/DayField";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { hostHref } from "@/layout/nav";
import {
    type Host,
    type TimelineEvent,
    type TimelineFilter,
    type TimelinePage,
    type TimelineSourceName,
    listHostTimeline,
} from "@/lib/api";
import type { Access } from "@/lib/permissions";
import { type PartialRows, usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { severityTone } from "@/lib/severity";
import { clockTime } from "@/lib/time";
import { type TableState, useTableState } from "@/lib/useTableState";
import { preparationSign } from "@/preparation/event";
import StateSign from "@/components/StateSign";

import { useHostContext } from "./HostContext";
import { CHANGE_KINDS, CHANGE_TYPES, changeLabel, kindLabel } from "./changes/changes";
import type { PluginUIProps } from "./plugins/registry";

import HiddenValue from "./plugins/shared/HiddenValue";
import { RedactionNotice } from "./plugins/shared/InventoryNotice";
import { NAME_HIDDEN } from "./plugins/sys-logins/authEventColumns";
import TimelineDetails from "./timeline/TimelineDetails";
import { hoursAround } from "./timeline/around";
import {
    type Entry,
    SOURCES,
    entryTime,
    entryTitle,
    entryUsers,
    eventTime,
    fold,
    isLive,
    missingSources,
    reach,
    sourceLabel,
} from "./timeline/timeline";
import { type T, useT, word } from "@/i18n";

const ICONS: Record<TimelineSourceName, LucideIcon> = {
    changes: GitCompareArrows,
    logins: LogIn,
    failed_logins: ShieldX,
    commands: SquareTerminal,
    connections: Plug,
    alerts: Bell,
    platypus: Activity,
};


const NAMES = Object.keys(SOURCES) as TimelineSourceName[];
const SEVERITIES = ["critical", "high", "medium", "low", "info"] as const;
const signOf = ({ events: [{ activity }] }: Entry) => activity && preparationSign(activity);
const severityOf = (e: TimelineEvent) => e.alert?.severity ?? e.change?.severity;

// The names of these are also in the links to this page: failed adds the
// failed logins, around is a time, and ahead shows what is dated later.
const FILTERS = ["source", "user", "severity", "kind", "change", "since", "until", "failed", "around", "ahead"] as const;
type State = TableState<(typeof FILTERS)[number]>;

const columnsOf = (t: T): ServerColumn<Entry>[] => [
    {
        id: "time",
        header: t("host:timeline.column.time"),
        phone: "left",
        className: "text-text-secondary tabular-nums",
        cell: (row) => <span title={eventTime(row.events[0])}>{entryTime(row)}</span>,
    },
    {
        id: "source",
        header: t("host:timeline.column.source"),
        phone: "right",
        className: "text-text-secondary",
        filter: { options: NAMES.map((value) => ({ value, label: sourceLabel(value) })) },
        cell: ({ events: [e] }) => {
            const Icon = ICONS[e.source];
            return (
                <span className="inline-flex items-center gap-2 align-middle">
                    <Icon className="size-4 shrink-0" />
                    {sourceLabel(e.source)}
                </span>
            );
        },
    },
    {
        id: "what",
        header: t("host:timeline.column.what"),
        primary: true,
        className: "min-w-60 whitespace-normal",
        cell: (row) => (
            <span className={row.events[0].command ? "line-clamp-3 font-mono wrap-anywhere" : "line-clamp-3 wrap-anywhere"}>
                {signOf(row) && <StateSign state={signOf(row)!} className="mr-1.5 inline-block align-[-2px]" />}
                {entryTitle(row)}
                {isLive(row) && (
                    <Badge tone="success" className="ml-2">
                        {t("host:timeline.live")}
                    </Badge>
                )}
            </span>
        ),
    },
    {
        id: "user",
        header: t("host:timeline.column.user"),
        phone: "below",
        filter: { single: true, mono: true, text: t("host:timeline.userName") },
        cell: (row) => <Users row={row} />,
    },
    {
        id: "severity",
        header: t("host:timeline.column.severity"),
        phone: "beside",
        filter: { more: true, options: SEVERITIES.map((value) => ({ value, label: t(`security:severity.${value}`) })) },
        cell: ({ events: [e] }) => {
            const severity = severityOf(e);
            return severity && severity !== "info" ? <Badge tone={severityTone(severity)}>{word("security:severity", severity)}</Badge> : null;
        },
    },
    {
        id: "kind",
        header: t("host:timeline.column.area"),
        hidden: true,
        className: "text-text-secondary",
        filter: { more: true, options: CHANGE_KINDS.map((value) => ({ value, label: kindLabel(value) })) },
        cell: ({ events: [{ change }] }) => change && kindLabel(change.kind),
    },
    {
        id: "change",
        header: t("host:timeline.column.change"),
        hidden: true,
        className: "text-text-secondary",
        filter: { more: true, options: CHANGE_TYPES.map((value) => ({ value, label: changeLabel(value) })) },
        cell: ({ events: [{ change }] }) => change && changeLabel(change.change),
    },
];

function Users({ row }: { row: Entry }) {
    const t = useT();
    const users = entryUsers(row);
    if (!users[0]) return null;
    return (
        <span className="text-text-secondary">
            <HiddenValue value={users[0]} why={row.events[0].login && t(NAME_HIDDEN)} />
            {users.length > 1 && t("host:timeline.moreUsers", { n: users.length - 1 })}
        </span>
    );
}

// The last second of 9999: later than any event a host can date.
const EVER = 253_402_300_799;

// filterOf is what the API is asked for. The days are those of the browser, as
// the headings are.
function filterOf({ q, filters }: State, can: Access["can"]): TimelineFilter {
    const { source, user, severity, kind, change, since, until, failed, around, ahead } = filters;
    const day = (value?: string) => (value && dayjs(value).isValid() ? dayjs(value) : undefined);
    const hours = hoursAround(around[0]);
    // All that may be read, and the failed logins, has to be asked for by name.
    const all = failed.length > 0 && source.length === 0 && can("inventory:history") ? NAMES.filter((s) => can(SOURCES[s])) : source;
    return {
        source: all,
        severity,
        kind,
        change,
        user: user[0],
        q: q.trim(),
        since: hours?.since ?? day(since[0])?.unix(),
        until: hours?.until ?? day(until[0])?.add(1, "day").unix() ?? (ahead.length > 0 ? EVER : undefined),
    };
}

// TimelineTab is what happened on the host and to it, by day, the newest
// first (#468).
export default function TimelineTab({ projectID, hostID, active }: Pick<PluginUIProps, "projectID" | "hostID" | "active">) {
    const t = useT();
    const project = useCurrentProject();
    const { access, host } = useHostContext();
    const columns = useMemo(() => columnsOf(t), [t]);
    const state = useTableState(FILTERS);
    const { filters } = state;
    const filter = filterOf(state, access.can);
    const page = usePagedList<TimelineEvent, TimelinePage>(
        [...qk.hostTimeline(projectID, hostID), filter],
        (cursor) => listHostTimeline(projectID, hostID, filter, cursor),
        { enabled: active && (access.known || filters.failed.length === 0), keepPrevious: true },
    );
    const onlyConnections = filters.source.length === 1 && filters.source[0] === "connections";
    const rows = page.items && (fold(page.items, onlyConnections) as PartialRows<Entry>);
    const hours = hoursAround(filters.around[0]);
    const day = (id: "since" | "until", label: string) => (
        <DayField label={label} local value={filters[id][0] ?? ""} onChange={(v) => state.setFilter(id, v ? [v] : [])} />
    );
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            <RedactionNotice
                redaction={page.first?.redaction}
                masked={page.first?.masked_values}
                hidden={t("host:timeline.hidden")}
            />
            <DataTable<Entry>
                mode="server"
                id="host-timeline"
                noun="event"
                state={state}
                columns={columns}
                page={{ ...page, items: rows }}
                // A row can stand for several.
                total={page.hasMore ? undefined : page.items?.length}
                rowID={(row) => row.id}
                group={(row) => row.day}
                detail={(row) => <TimelineDetails entry={row} slug={project.slug} hostID={hostID} />}
                search={t("host:timeline.search")}
                toolbar={
                    <>
                        {!hours && day("since", t("host:timeline.since"))}
                        {!hours && day("until", t("host:timeline.until"))}
                        {access.can("inventory:history") && filters.source.length === 0 && (
                            <CheckboxLabel checked={filters.failed.length > 0} onChange={(on) => state.setFilter("failed", on ? ["1"] : [])}>
                                {sourceLabel("failed_logins")}
                            </CheckboxLabel>
                        )}
                    </>
                }
                notice={<Notices page={page.first} state={state} at={hours?.at} />}
                empty={
                    <StateView
                        state="empty"
                        icon={<History />}
                        title={t("host:timeline.empty")}
                        description={t("host:timeline.emptyHint")}
                    />
                }
            />
            {page.first && <Footer host={host} page={page.first} filter={filter} state={state} history={hostHref(project.slug, hostID, "history")} />}
        </div>
    );
}

function Notices({ page, state, at }: { page?: TimelinePage; state: State; at?: number }) {
    const t = useT();
    const action = (label: string, onClick: () => void) => (
        <Button size="sm" variant="outline" onClick={onClick}>
            {label}
        </Button>
    );
    const ahead = page?.ahead ?? 0;
    return (
        <>
            {at && (
                <Alert action={action(t("host:timeline.allTimes"), () => state.setFilter("around", []))}>
                    {t("host:timeline.aroundTime", { time: clockTime(at * 1000)! })}
                </Alert>
            )}
            {ahead > 0 && (
                <Alert tone="warning" action={action(t("host:timeline.showAhead"), () => state.setFilter("ahead", ["1"]))}>
                    {ahead >= 1000 ? t("host:timeline.aheadMany") : t("host:timeline.ahead", { count: ahead })}
                </Alert>
            )}
        </>
    );
}

// Footer says what the list does not have, so that nothing there is not taken
// for nothing happened.
function Footer({ host, page, filter, state, history }: { host: Host; page: TimelinePage; filter: TimelineFilter; state: State; history: string }) {
    const t = useT();
    const lines: ReactNode[] = missingSources(page.sources);
    if (filter.q && !filter.since && page.since_unix) {
        const from = dayjs(page.since_unix * 1000);
        lines.unshift(
            <>
                {t("host:timeline.searchedTo", { day: from.format(t("host:timeline.format.day")) })}
                {t("common:space")}
                <Button
                    size="xs"
                    variant="link"
                    className="h-auto p-0"
                    onClick={() => state.setFilter("since", [from.subtract(30, "day").format("YYYY-MM-DD")])}
                >
                    {t("host:timeline.searchMore")}
                </Button>
            </>,
        );
    }
    if (page.undated_until_unix) {
        lines.push(
            <>
                {t("host:timeline.undated", { time: clockTime(page.undated_until_unix * 1000)! })}
                {t("common:space")}
                <Link className="text-info hover:underline" to={history}>
                    {t("host:timeline.open.history")}
                </Link>
            </>,
        );
    }
    lines.push(reach(page.sources, host));
    if (page.sources.some((s) => s.shown && s.source === "changes")) {
        lines.push(t("host:timeline.changesNote"));
    }
    return (
        <ul className="grid gap-1 text-xs text-text-secondary">
            {lines.map((line, i) => line && <li key={i}>{line}</li>)}
        </ul>
    );
}
