import { useQuery, useQueryClient } from "@tanstack/react-query";
import { LogIn } from "lucide-react";
import { type ReactNode, useState } from "react";

import Card from "@/components/Card";
import DataList from "@/components/DataList";
import InlineError from "@/components/InlineError";
import LoadMoreButton from "@/components/LoadMoreButton";
import OptionSelect from "@/components/OptionSelect";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import Toolbar from "@/components/Toolbar";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import {
    Table,
    TableBody,
    TableCell,
    TableHead,
    TableHeader,
    TableRow,
} from "@/components/ui/table";
import {
    AUTH_EVENT_KINDS,
    AUTH_EVENT_SOURCES,
    type AuthCoverage,
    type AuthEvent,
    type AuthEventFilter,
    type AuthEventsPage,
    type AuthEventsSummary,
    type AuthLogin,
    type AuthTally,
    getAuthEventsSummary,
    listHostAuthEvents,
    refreshHostAuthEvents,
} from "@/lib/api";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { dayToUnix, formatSeconds, fromNow } from "@/lib/time";
import { useDebouncedValue } from "@/lib/useDebouncedValue";

import type { PluginUIProps } from "../registry";
import CollectNow from "../shared/CollectNow";
import CollectionStatus from "../shared/CollectionStatus";
import HiddenValue from "../shared/HiddenValue";
import { RedactionNotice } from "../shared/InventoryNotice";

const NAME_HIDDEN =
    "Someone typed this name and did not get in, and it is no account here: it may be a password. Seeing it needs inventory:secrets";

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
                    left={
                        <CollectionStatus
                            projectID={projectID}
                            hostID={hostID}
                            kind="auth_events"
                            active={active}
                            // Coverage has them, with what they mean.
                            hideWarnings
                        />
                    }
                    right={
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
                />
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

const from = (e: { remote_ip?: string; remote_host?: string }) => e.remote_ip || e.remote_host;

function Logins({ rows }: { rows: AuthLogin[] }) {
    if (rows.length === 0) return <span className="text-text-secondary">None</span>;
    return (
        <ul>
            {rows.map((l, i) => (
                <li key={`${l.user}-${l.tty}-${i}`} title={localUs(l.ts_us)}>
                    <span className="font-mono">{l.user}</span>{" "}
                    <span className="text-text-secondary">
                        {agoUs(l.ts_us)}
                        {from(l) && (
                            <>
                                {" "}
                                from <span className="font-mono">{from(l)}</span>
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

interface Draft {
    kind: string;
    result: string;
    source: string;
    user: string;
    remote: string;
    since: string;
    until: string;
}
const NO_FILTER: Draft = { kind: "", result: "", source: "", user: "", remote: "", since: "", until: "" };
const isEmpty = (d: Draft) => Object.values(d).every((v) => v === "");

const toFilter = ({ since, until, user, remote, ...d }: Draft): AuthEventFilter => ({
    ...d,
    user: user.trim(),
    remote: remote.trim(),
    since: dayToUnix(since, false),
    until: dayToUnix(until, true),
});

function Timeline({ projectID, hostID, active }: { projectID: string; hostID: string; active: boolean }) {
    const [draft, setDraft] = useState(NO_FILTER);
    const applied = useDebouncedValue(draft, 300, isEmpty);
    const events = usePagedList<AuthEvent, AuthEventsPage>(
        [...qk.hostAuthEvents(projectID, hostID), "timeline", applied],
        (cursor) => listHostAuthEvents(projectID, hostID, toFilter(applied), cursor),
        { enabled: active },
    );
    return (
        <Section title="Timeline" aside="By the host's clock, newest first">
            <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
                <Filters draft={draft} onChange={(change) => setDraft((d) => ({ ...d, ...change }))} />
                <RedactionNotice redaction={events.first?.redaction} masked={events.first?.masked_values} />
                {!events.items ? (
                    <StateView state="loading" what="the timeline" error={events.error} onRetry={events.refetch} />
                ) : events.items.length === 0 ? (
                    isEmpty(applied) ? (
                        <StateView
                            state="empty"
                            title="No events"
                            description="The logs that could be read have no logins, sudo or boots."
                        />
                    ) : (
                        <StateView state="no-match" what="events" onClear={() => setDraft(NO_FILTER)} />
                    )
                ) : (
                    <>
                        <EventTable events={events.items} />
                        {events.hasMore && <LoadMoreButton loading={events.loadingMore} onClick={events.loadMore} />}
                    </>
                )}
            </div>
        </Section>
    );
}

function Filters({ draft, onChange }: { draft: Draft; onChange: (change: Partial<Draft>) => void }) {
    const select = (key: keyof Draft, label: string, options: { value: string; label: string }[]) => (
        <OptionSelect
            size="sm"
            aria-label={label}
            value={draft[key]}
            onChange={(v) => onChange({ [key]: v })}
            options={options}
        />
    );
    const input = (key: keyof Draft, label: string, type = "text") => (
        <Input
            aria-label={label}
            placeholder={label}
            title={type === "date" ? `${label}, in UTC` : `${label}, exactly`}
            type={type}
            value={draft[key]}
            onChange={(e) => onChange({ [key]: e.target.value })}
            className="h-8 w-36"
        />
    );
    return (
        <div role="search" aria-label="Filter the timeline" className="flex flex-wrap items-center gap-2">
            {select("kind", "Kind", [
                { value: "", label: "All kinds" },
                ...Object.entries(AUTH_EVENT_KINDS).map(([value, label]) => ({ value, label })),
            ])}
            {select("result", "Result", [
                { value: "", label: "Any result" },
                { value: "success", label: "Success" },
                { value: "failure", label: "Failure" },
            ])}
            {select("source", "Log", [
                { value: "", label: "All logs" },
                ...AUTH_EVENT_SOURCES.map((s) => ({ value: s, label: s })),
            ])}
            {input("user", "User")}
            {input("remote", "Address or host")}
            {input("since", "Since", "date")}
            {input("until", "Until", "date")}
        </div>
    );
}

function EventTable({ events }: { events: AuthEvent[] }) {
    return (
        <Card flush data-testid="login-timeline">
            <Table>
                <TableHeader>
                    <TableRow>
                        <TableHead>Time</TableHead>
                        <TableHead>Event</TableHead>
                        <TableHead>User</TableHead>
                        <TableHead>From</TableHead>
                        <TableHead>Details</TableHead>
                        <TableHead>Log</TableHead>
                    </TableRow>
                </TableHeader>
                <TableBody>
                    {events.map((e) => (
                        <TableRow key={e.id}>
                            <TableCell className="text-text-secondary" title={e.ts_inferred ? "The log has no year or time zone; they were worked out" : undefined}>
                                {localUs(e.ts_us)}
                                {e.ts_inferred && " (about)"}
                            </TableCell>
                            <TableCell>
                                <Badge tone={e.success === false ? "danger" : "neutral"} dot={e.success !== false}>
                                    {AUTH_EVENT_KINDS[e.kind] ?? e.kind}
                                </Badge>
                                {!!e.count && <span className="ml-1 text-xs text-text-muted">{e.count} times</span>}
                            </TableCell>
                            <TableCell>
                                {e.user ? <HiddenValue value={e.user} why={NAME_HIDDEN} /> : <None />}
                                {e.target_user && (
                                    <span className="text-text-secondary">
                                        {" "}
                                        as <span className="font-mono">{e.target_user}</span>
                                    </span>
                                )}
                            </TableCell>
                            <TableCell className="font-mono text-text-secondary">
                                {from(e) || e.tty || <None />}
                            </TableCell>
                            <TableCell className="min-w-60 text-xs whitespace-normal text-text-secondary">
                                <Details event={e} />
                            </TableCell>
                            <TableCell className="text-xs text-text-muted" title={e.duplicate_of && "Also recorded by another log"}>
                                {e.sources.join(", ")}
                                {e.duplicate_of && " (duplicate)"}
                            </TableCell>
                        </TableRow>
                    ))}
                </TableBody>
            </Table>
        </Card>
    );
}

const None = () => <span className="font-sans text-text-muted">None</span>;

const ENDS: Record<string, string> = {
    logout: "logged out",
    session_closed: "session closed",
    boot: "ended by a restart",
    shutdown: "ended by a shutdown",
};

function Details({ event: e }: { event: AuthEvent }) {
    const parts: ReactNode[] = [];
    if (e.command) parts.push(<span className="font-mono wrap-anywhere">{e.command}</span>);
    if (e.method) parts.push(e.method);
    if (e.key_fingerprint) parts.push(<span className="font-mono wrap-anywhere">{e.key_fingerprint}</span>);
    if (e.session) parts.push(`${ENDS[e.session.end] ?? e.session.end} after ${formatSeconds(e.session.seconds)}`);
    if (e.reason) parts.push(e.reason);
    if (parts.length === 0) return e.service ?? <None />;
    return (
        <span className="flex flex-wrap gap-x-3">
            {parts.map((p, i) => (
                <span key={i}>{p}</span>
            ))}
        </span>
    );
}
