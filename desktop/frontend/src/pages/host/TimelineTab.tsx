import dayjs from "dayjs";
import { Activity, Bell, GitCompareArrows, History, LogIn, type LucideIcon, Plug, ShieldX, SquareTerminal } from "lucide-react";
import type { ReactNode } from "react";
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

import { useHostContext } from "./HostContext";
import { CHANGE_LABEL, KIND_LABEL } from "./changes/changes";
import type { PluginUIProps } from "./plugins/registry";
import { filterOptions } from "./plugins/shared/flags";
import HiddenValue from "./plugins/shared/HiddenValue";
import { RedactionNotice } from "./plugins/shared/InventoryNotice";
import { NAME_HIDDEN } from "./plugins/sys-logins/authEventColumns";
import TimelineDetails from "./timeline/TimelineDetails";
import {
    type Entry,
    SOURCES,
    entryTime,
    entryTitle,
    entryUsers,
    eventTime,
    fold,
    hoursAround,
    isLive,
    missingSources,
    reach,
} from "./timeline/timeline";
import { t } from "@/i18n";

const ICONS: Record<TimelineSourceName, LucideIcon> = {
    changes: GitCompareArrows,
    logins: LogIn,
    failed_logins: ShieldX,
    commands: SquareTerminal,
    connections: Plug,
    alerts: Bell,
    platypus: Activity,
};

const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
const NAMES = Object.keys(SOURCES) as TimelineSourceName[];
const severityOf = (e: TimelineEvent) => e.alert?.severity ?? e.change?.severity;

// The names of these are also in the links to this page: failed adds the
// failed logins, around is a time, and ahead shows what is dated later.
const FILTERS = ["source", "user", "severity", "kind", "change", "since", "until", "failed", "around", "ahead"] as const;
type State = TableState<(typeof FILTERS)[number]>;

const COLUMNS: ServerColumn<Entry>[] = [
    {
        id: "time",
        header: "Time",
        phone: "left",
        className: "text-text-secondary tabular-nums",
        cell: (row) => <span title={eventTime(row.events[0])}>{entryTime(row)}</span>,
    },
    {
        id: "source",
        header: "Source",
        phone: "right",
        className: "text-text-secondary",
        filter: { options: NAMES.map((value) => ({ value, label: SOURCES[value].label })) },
        cell: ({ events: [e] }) => {
            const Icon = ICONS[e.source];
            return (
                <span className="inline-flex items-center gap-2 align-middle">
                    <Icon className="size-4 shrink-0" />
                    {SOURCES[e.source].label}
                </span>
            );
        },
    },
    {
        id: "what",
        header: "What",
        primary: true,
        className: "min-w-60 md:whitespace-normal",
        cell: (row) => (
            <span className={row.events[0].command ? "line-clamp-3 font-mono wrap-anywhere" : "line-clamp-3 wrap-anywhere"}>
                {entryTitle(row)}
                {isLive(row) && (
                    <Badge tone="success" className="ml-2">
                        live
                    </Badge>
                )}
            </span>
        ),
    },
    {
        id: "user",
        header: "User",
        phone: "below",
        filter: { single: true, mono: true, text: "User name" },
        cell: (row) => <Users row={row} />,
    },
    {
        id: "severity",
        header: "Severity",
        phone: "beside",
        filter: { more: true, options: ["critical", "high", "medium", "low", "info"].map((value) => ({ value, label: capital(value) })) },
        cell: ({ events: [e] }) => {
            const severity = severityOf(e);
            return severity && severity !== "info" ? <Badge tone={severityTone(severity)}>{capital(severity)}</Badge> : null;
        },
    },
    {
        id: "kind",
        header: "Area",
        hidden: true,
        className: "text-text-secondary",
        filter: { more: true, options: filterOptions(KIND_LABEL) },
        cell: ({ events: [{ change }] }) => change && KIND_LABEL[change.kind],
    },
    {
        id: "change",
        header: "Change",
        hidden: true,
        className: "text-text-secondary",
        filter: { more: true, options: filterOptions(CHANGE_LABEL) },
        cell: ({ events: [{ change }] }) => change && CHANGE_LABEL[change.change],
    },
];

function Users({ row }: { row: Entry }) {
    const users = entryUsers(row);
    if (!users[0]) return null;
    return (
        <span className="text-text-secondary">
            <HiddenValue value={users[0]} why={row.events[0].login && t(NAME_HIDDEN)} />
            {users.length > 1 && ` and ${users.length - 1} more`}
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
    const all = failed.length > 0 && source.length === 0 && can("inventory:history") ? NAMES.filter((s) => can(SOURCES[s].needs)) : source;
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
    const project = useCurrentProject();
    const { access } = useHostContext();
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
                hidden="Commands, serial numbers and names that may be passwords are hidden"
            />
            <DataTable<Entry>
                mode="server"
                id="host-timeline"
                noun="event"
                state={state}
                columns={COLUMNS}
                page={{ ...page, items: rows }}
                // A row can stand for several.
                total={page.hasMore ? undefined : page.items?.length}
                rowID={(row) => row.id}
                group={(row) => row.day}
                detail={(row) => <TimelineDetails entry={row} slug={project.slug} hostID={hostID} />}
                search="Search events"
                toolbar={
                    <>
                        {!hours && day("since", "Since")}
                        {!hours && day("until", "Until")}
                        {access.can("inventory:history") && filters.source.length === 0 && (
                            <CheckboxLabel checked={filters.failed.length > 0} onChange={(on) => state.setFilter("failed", on ? ["1"] : [])}>
                                Failed logins
                            </CheckboxLabel>
                        )}
                    </>
                }
                notice={<Notices page={page.first} state={state} at={hours?.at} />}
                empty={
                    <StateView
                        state="empty"
                        icon={<History />}
                        title="Nothing happened yet"
                        description="Logins, commands, changes and alerts of this host appear here once they are collected."
                    />
                }
            />
            {page.first && <Footer page={page.first} filter={filter} state={state} history={hostHref(project.slug, hostID, "history")} />}
        </div>
    );
}

function Notices({ page, state, at }: { page?: TimelinePage; state: State; at?: number }) {
    const action = (label: string, onClick: () => void) => (
        <Button size="sm" variant="outline" onClick={onClick}>
            {label}
        </Button>
    );
    const ahead = page?.ahead ?? 0;
    return (
        <>
            {at && (
                <Alert action={action("Show all times", () => state.setFilter("around", []))}>
                    One hour before to one hour after {clockTime(at * 1000)}.
                </Alert>
            )}
            {ahead > 0 && (
                <Alert tone="warning" action={action("Show them", () => state.setFilter("ahead", ["1"]))}>
                    {ahead >= 1000 ? "1,000 events or more are" : ahead === 1 ? "1 event is" : `${ahead} events are`} dated in the
                    future and not listed: the clock of the host is or was ahead.
                </Alert>
            )}
        </>
    );
}

// Footer says what the list does not have, so that nothing there is not taken
// for nothing happened.
function Footer({ page, filter, state, history }: { page: TimelinePage; filter: TimelineFilter; state: State; history: string }) {
    const lines: ReactNode[] = missingSources(page.sources);
    if (filter.q && !filter.since && page.since_unix) {
        const from = dayjs(page.since_unix * 1000);
        lines.unshift(
            <>
                Searched back to {from.format("D MMM YYYY")}.{" "}
                <Button
                    size="xs"
                    variant="link"
                    className="h-auto p-0"
                    onClick={() => state.setFilter("since", [from.subtract(30, "day").format("YYYY-MM-DD")])}
                >
                    Search 30 days more
                </Button>
            </>,
        );
    }
    if (page.undated_until_unix) {
        lines.push(
            <>
                Commands without a time that were first seen until {clockTime(page.undated_until_unix * 1000)} are not listed.{" "}
                <Link className="text-info hover:underline" to={history}>
                    Open Command history
                </Link>
            </>,
        );
    }
    lines.push(reach(page.sources));
    if (page.sources.some((s) => s.shown && s.source === "changes")) {
        lines.push("Who made a change is not known, and what came and went between two collections is not seen.");
    }
    return (
        <ul className="grid gap-1 text-xs text-text-secondary">
            {lines.map((line, i) => line && <li key={i}>{line}</li>)}
        </ul>
    );
}
