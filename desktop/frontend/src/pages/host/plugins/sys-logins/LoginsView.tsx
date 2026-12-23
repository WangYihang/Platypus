import { useQuery, useQueryClient } from "@tanstack/react-query";
import { LogIn } from "lucide-react";
import { useMemo } from "react";

import DataList from "@/components/DataList";
import DataTable, { type ServerColumn } from "@/components/DataTable";
import DayField from "@/components/DayField";
import InlineError from "@/components/InlineError";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import Toolbar from "@/components/Toolbar";
import { Alert } from "@/components/ui/alert";
import {
    type AuthCoverage,
    type AuthEvent,
    type AuthEventsPage,
    type AuthEventsSummary,
    type AuthLogin,
    type AuthTally,
    getAuthEventsSummary,
    listHostAuthEvents,
    refreshHostAuthEvents,
} from "@/lib/api";
import { useCurrentProject } from "@/layout/ProjectShell";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { dayToUnix, fromNow } from "@/lib/time";
import { useTableState } from "@/lib/useTableState";

import AroundLink from "../../timeline/AroundLink";
import type { PluginUIProps } from "../registry";
import CollectNow from "../shared/CollectNow";
import CollectionStatus from "../shared/CollectionStatus";
import { RedactionNotice } from "../shared/InventoryNotice";
import { AUTH_EVENT_COLUMNS, KIND_OPTIONS, RESULT_OPTIONS, SOURCE_OPTIONS, loginFrom } from "./authEventColumns";

const local = (unix: number) => new Date(unix * 1000).toLocaleString();
const localUs = (us: number) => new Date(us / 1000).toLocaleString();
const agoUs = (us: number) => fromNow(new Date(us / 1000));

// LoginsView is the stored login timeline of the host (#445): who got in,
// who tried, who used sudo, and since when that is complete.
export default function LoginsView({ projectID, hostID, active }: PluginUIProps) {
    const queryClient = useQueryClient();
    const key = qk.hostAuthEvents(projectID, hostID);
    const query = useQuery({
        queryKey: [...key, "summary"],
        queryFn: () => getAuthEventsSummary(projectID, hostID),
        enabled: active,
    });
    const summary = query.data;
    if (!summary) {
        return <StateView state="loading" what="the logins" error={query.error} onRetry={query.refetch} />;
    }
    const collected = summary.coverage.sources.length > 0;
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-7">
            <div className="grid gap-3">
                <Toolbar
                    actions={
                        <CollectNow
                            projectID={projectID}
                            hostID={hostID}
                            collect={() => refreshHostAuthEvents(projectID, hostID)}
                            done={(res) => {
                                void queryClient.invalidateQueries({ queryKey: key });
                                return `Collected ${res.new_events} new events`;
                            }}
                        />
                    }
                >
                    <CollectionStatus
                        projectID={projectID}
                        hostID={hostID}
                        kind="auth_events"
                        active={active}
                        // Coverage has them, with what they mean.
                        hideWarnings
                    />
                </Toolbar>
                <InlineError error={query.error} onRetry={query.refetch} />
                {summary.names_hidden && (
                    <Alert>
                        Names that may be passwords typed by mistake read “Hidden”: your project role lacks
                        inventory:secrets.
                    </Alert>
                )}
            </div>
            {collected ? (
                <>
                    <Summary summary={summary} />
                    <Coverage coverage={summary.coverage} />
                    <Timeline projectID={projectID} hostID={hostID} active={active} />
                </>
            ) : (
                <StateView
                    state="empty"
                    icon={<LogIn />}
                    title="No logins were collected yet"
                    description="They are read from the host's logs when the agent connects, on a schedule, and with “Collect now”. The first time goes 30 days back."
                />
            )}
        </div>
    );
}

function Summary({ summary }: { summary: AuthEventsSummary }) {
    const c = summary.counts;
    const failed = (["login_failed", "invalid_user", "login_denied"] as const).reduce((n, k) => n + (c[k] ?? 0), 0);
    return (
        <Section title="Summary" aside={`Since ${new Date(summary.since_unix * 1000).toLocaleDateString()}`}>
            <div className="grid gap-x-10 gap-y-6 lg:grid-cols-2">
                <DataList
                    className="border-t border-border"
                    items={[
                        { label: "Logins", value: c.login ?? 0 },
                        { label: "Failed attempts", value: failed },
                        { label: "sudo", value: c.sudo ?? 0 },
                        { label: "su", value: c.su ?? 0 },
                        { label: "Boots", value: c.boot ?? 0 },
                        {
                            label: "Logged in now",
                            value: <Sessions summary={summary} />,
                        },
                    ]}
                />
                <DataList
                    className="border-t border-border"
                    items={[
                        { label: "Failed most, from", value: <Tallies rows={summary.top_failed_remotes} /> },
                        {
                            label: "Failed most, as",
                            value: (
                                <>
                                    <Tallies rows={summary.top_failed_users} />
                                    {!!summary.hidden_name_failures && (
                                        <div className="text-text-secondary">
                                            {summary.hidden_name_failures} with a hidden name
                                        </div>
                                    )}
                                </>
                            ),
                        },
                        { label: "Last logins", value: <Logins rows={summary.last_logins.slice(0, 5)} /> },
                    ]}
                />
            </div>
        </Section>
    );
}

function Sessions({ summary }: { summary: AuthEventsSummary }) {
    if (!summary.sessions) return <span className="text-text-secondary">Not known</span>;
    const at = summary.sessions_at_unix;
    return (
        <>
            {summary.sessions.length === 0 ? "Nobody" : <Logins rows={summary.sessions} />}
            {at && <div className="text-xs text-text-muted">At the last collection, {fromNow(new Date(at * 1000))}</div>}
        </>
    );
}

function Tallies({ rows }: { rows: AuthTally[] }) {
    if (rows.length === 0) return <span className="text-text-secondary">None</span>;
    return (
        <ul>
            {rows.slice(0, 5).map((r) => (
                <li key={r.value} className="flex justify-between gap-4" title={`Last ${localUs(r.last_us)}`}>
                    <span className="min-w-0 truncate font-mono">{r.value}</span>
                    <span className="text-text-secondary tabular-nums">{r.failures}</span>
                </li>
            ))}
        </ul>
    );
}

function Logins({ rows }: { rows: AuthLogin[] }) {
    if (rows.length === 0) return <span className="text-text-secondary">None</span>;
    return (
        <ul>
            {rows.map((l, i) => (
                <li key={`${l.user}-${l.tty}-${i}`} title={localUs(l.ts_us)}>
                    <span className="font-mono">{l.user}</span>{" "}
                    <span className="text-text-secondary">
                        {agoUs(l.ts_us)}
                        {loginFrom(l) && (
                            <>
                                {" "}
                                from <span className="font-mono">{loginFrom(l)}</span>
                            </>
                        )}
                    </span>
                </li>
            ))}
        </ul>
    );
}

// Coverage says since when the timeline has every event, and what is
// missing, so that no login shown is not read as nobody logged in.
function Coverage({ coverage }: { coverage: AuthCoverage }) {
    const gaps = coverage.gaps ?? [];
    const missing = coverage.sources.filter((s) => !s.available);
    const read = coverage.sources.filter((s) => s.available);
    return (
        <Section title="Coverage">
            <div className="grid gap-3">
                <p className="text-text-secondary">
                    {coverage.complete_from_unix
                        ? `Every event the readable logs had since ${local(coverage.complete_from_unix)} is here. Before that, some may be missing.`
                        : "Since when the timeline is complete is not known, so events may be missing."}{" "}
                    {read.length > 0 && `Read from ${[...new Set(read.map((s) => s.path))].join(", ")}.`}
                </p>
                {missing.length > 0 && (
                    <Alert title="Logs that could not be read">
                        <ul className="list-disc pl-4 text-xs">
                            {missing.map((s) => (
                                <li key={`${s.source}-${s.path}`}>
                                    <span className="font-mono">{s.path || s.source}</span>
                                    {s.reason && `: ${s.reason.replaceAll("_", " ")}`}
                                </li>
                            ))}
                        </ul>
                    </Alert>
                )}
                {gaps.length > 0 && (
                    <Alert tone="warning" title={`${gaps.length} ${gaps.length === 1 ? "gap" : "gaps"} in the timeline`}>
                        <ul className="list-disc pl-4 text-xs">
                            {gaps.map((g, i) => (
                                <li key={i}>
                                    {g.log}: {local(g.from_unix)} to {local(g.to_unix)}, {g.reason}.{" "}
                                    {g.open ? "The next collection goes on there." : "It will stay."}
                                </li>
                            ))}
                        </ul>
                    </Alert>
                )}
            </div>
        </Section>
    );
}

const { time, user, kind, remote, details, source } = AUTH_EVENT_COLUMNS;

const columns = (slug: string, hostID: string): ServerColumn<AuthEvent>[] => [
    time,
    { ...kind, filter: { single: true, options: KIND_OPTIONS } },
    { ...user, filter: { single: true, mono: true, text: "User name" } },
    { ...remote, filter: { single: true, mono: true, text: "Address or host" } },
    { ...details, filter: { chip: "Result", single: true, more: true, options: RESULT_OPTIONS } },
    { ...source, filter: { single: true, more: true, options: SOURCE_OPTIONS } },
    {
        id: "around",
        header: "Timeline",
        actions: true,
        phone: "below",
        cell: (e) => <AroundLink icon slug={slug} hostID={hostID} at={e.ts_us / 1e6} failed={e.success === false} />,
    },
];

const FILTERS = ["kind", "user", "remote", "details", "source", "since", "until"] as const;

function Timeline({ projectID, hostID, active }: { projectID: string; hostID: string; active: boolean }) {
    const { slug } = useCurrentProject();
    const shown = useMemo(() => columns(slug, hostID), [slug, hostID]);
    const state = useTableState(FILTERS);
    const { kind, user, remote, details, source, since, until } = state.filters;
    const filter = {
        kind: kind[0],
        user: user[0],
        remote: remote[0],
        result: details[0],
        source: source[0],
        since: dayToUnix(since[0], false),
        until: dayToUnix(until[0], true),
    };
    const events = usePagedList<AuthEvent, AuthEventsPage>(
        [...qk.hostAuthEvents(projectID, hostID), "timeline", filter],
        (cursor) => listHostAuthEvents(projectID, hostID, filter, cursor),
        { enabled: active, keepPrevious: true },
    );
    const day = (id: "since" | "until", label: string) => (
        <DayField
            label={label}
            value={state.filters[id][0] ?? ""}
            onChange={(v) => state.setFilter(id, v ? [v] : [])}
        />
    );
    return (
        <Section title="Timeline" aside="By the host's clock, newest first">
            <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
                <RedactionNotice redaction={events.first?.redaction} masked={events.first?.masked_values} />
                <DataTable<AuthEvent>
                    mode="server"
                    id="login-timeline"
                    noun="event"
                    state={state}
                    columns={shown}
                    page={events}
                    rowID={(e) => e.id}
                    toolbar={
                        <>
                            {day("since", "Since")}
                            {day("until", "Until")}
                        </>
                    }
                    empty={
                        <StateView
                            state="empty"
                            title="No events"
                            description="The logs that could be read have no logins, sudo or boots."
                        />
                    }
                />
            </div>
        </Section>
    );
}
