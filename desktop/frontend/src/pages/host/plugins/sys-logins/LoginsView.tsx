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
import { SOURCE_OPTIONS, authEventColumns, kindOptions, loginFrom, resultOptions } from "./authEventColumns";
import { locale, type T, useT } from "@/i18n";
import Trans from "@/i18n/Trans";

const local = (unix: number) => new Date(unix * 1000).toLocaleString(locale());
const localUs = (us: number) => new Date(us / 1000).toLocaleString(locale());
const agoUs = (us: number) => fromNow(new Date(us / 1000));

// LoginsView is the stored login timeline of the host (#445): who got in,
// who tried, who used sudo, and since when that is complete.
export default function LoginsView({ projectID, hostID, active }: PluginUIProps) {
    const t = useT();
    const queryClient = useQueryClient();
    const key = qk.hostAuthEvents(projectID, hostID);
    const query = useQuery({
        queryKey: [...key, "summary"],
        queryFn: () => getAuthEventsSummary(projectID, hostID),
        enabled: active,
    });
    const summary = query.data;
    if (!summary) {
        return <StateView state="loading" what={t("collected:logins.what")} error={query.error} onRetry={query.refetch} />;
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
                                return t("collected:logins.collected", { count: res.new_events });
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
                        {t("collected:logins.namesHidden")}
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
                    title={t("collected:logins.notYet")}
                    description={t("collected:logins.notYetWhy")}
                />
            )}
        </div>
    );
}

function Summary({ summary }: { summary: AuthEventsSummary }) {
    const t = useT();
    const c = summary.counts;
    const failed = (["login_failed", "invalid_user", "login_denied"] as const).reduce((n, k) => n + (c[k] ?? 0), 0);
    return (
        <Section title={t("collected:logins.summary")} aside={t("collected:logins.sinceDay", { day: new Date(summary.since_unix * 1000).toLocaleDateString(locale()) })}>
            <div className="grid gap-x-10 gap-y-6 lg:grid-cols-2">
                <DataList
                    className="border-t border-border"
                    items={[
                        { label: t("collected:logins.logins"), value: c.login ?? 0 },
                        { label: t("collected:logins.failed"), value: failed },
                        { label: t("collected:logins.kinds.sudo"), value: c.sudo ?? 0 },
                        { label: t("collected:logins.kinds.su"), value: c.su ?? 0 },
                        { label: t("collected:logins.boots"), value: c.boot ?? 0 },
                        {
                            label: t("collected:logins.now"),
                            value: <Sessions summary={summary} />,
                        },
                    ]}
                />
                <DataList
                    className="border-t border-border"
                    items={[
                        { label: t("collected:logins.failedFrom"), value: <Tallies rows={summary.top_failed_remotes} /> },
                        {
                            label: t("collected:logins.failedAs"),
                            value: (
                                <>
                                    <Tallies rows={summary.top_failed_users} />
                                    {!!summary.hidden_name_failures && (
                                        <div className="text-text-secondary">
                                            {t("collected:logins.hiddenFailures", { n: summary.hidden_name_failures })}
                                        </div>
                                    )}
                                </>
                            ),
                        },
                        { label: t("collected:logins.last"), value: <Logins rows={summary.last_logins.slice(0, 5)} /> },
                    ]}
                />
            </div>
        </Section>
    );
}

function Sessions({ summary }: { summary: AuthEventsSummary }) {
    const t = useT();
    if (!summary.sessions) return <span className="text-text-secondary">{t("collected:facts.notKnown")}</span>;
    const at = summary.sessions_at_unix;
    return (
        <>
            {summary.sessions.length === 0 ? t("collected:logins.nobody") : <Logins rows={summary.sessions} />}
            {at && <div className="text-xs text-text-muted">{t("collected:logins.asOf", { ago: fromNow(new Date(at * 1000)) })}</div>}
        </>
    );
}

function Tallies({ rows }: { rows: AuthTally[] }) {
    const t = useT();
    if (rows.length === 0) return <span className="text-text-secondary">{t("collected:facts.none")}</span>;
    return (
        <ul>
            {rows.slice(0, 5).map((r) => (
                <li key={r.value} className="flex justify-between gap-4" title={t("collected:logins.lastAt", { time: localUs(r.last_us) })}>
                    <span className="min-w-0 truncate font-mono">{r.value}</span>
                    <span className="text-text-secondary tabular-nums">{r.failures}</span>
                </li>
            ))}
        </ul>
    );
}

function Logins({ rows }: { rows: AuthLogin[] }) {
    const t = useT();
    if (rows.length === 0) return <span className="text-text-secondary">{t("collected:facts.none")}</span>;
    return (
        <ul>
            {rows.map((l, i) => (
                <li key={`${l.user}-${l.tty}-${i}`} title={localUs(l.ts_us)}>
                    <span className="font-mono">{l.user}</span>{" "}
                    <span className="text-text-secondary">
                        {loginFrom(l) ? (
                            <Trans
                                k="collected:logins.agoFrom"
                                values={{ ago: agoUs(l.ts_us) }}
                                parts={{ from: <span className="font-mono">{loginFrom(l)}</span> }}
                            />
                        ) : (
                            agoUs(l.ts_us)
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
    const t = useT();
    const gaps = coverage.gaps ?? [];
    const missing = coverage.sources.filter((s) => !s.available);
    const read = coverage.sources.filter((s) => s.available);
    return (
        <Section title={t("system:shared.coverage")}>
            <div className="grid gap-3">
                <p className="text-text-secondary">
                    {coverage.complete_from_unix
                        ? t("collected:logins.completeSince", { time: local(coverage.complete_from_unix) })
                        : t("collected:logins.completeUnknown")}
                    {t("common:space")}
                    {read.length > 0 &&
                        t("collected:logins.readFrom", { paths: [...new Set(read.map((s) => s.path))].join(t("collected:separator")) })}
                </p>
                {missing.length > 0 && (
                    <Alert title={t("collected:logins.unread")}>
                        <ul className="list-disc pl-4 text-xs">
                            {missing.map((s) => (
                                <li key={`${s.source}-${s.path}`}>
                                    <span className="font-mono">{s.path || s.source}</span>
                                    {s.reason && t("collected:logins.why", { reason: s.reason.replaceAll("_", " ") })}
                                </li>
                            ))}
                        </ul>
                    </Alert>
                )}
                {gaps.length > 0 && (
                    <Alert tone="warning" title={t("collected:logins.gaps", { count: gaps.length })}>
                        <ul className="list-disc pl-4 text-xs">
                            {gaps.map((g, i) => (
                                <li key={i}>
                                    {t(g.open ? "collected:logins.gapOpen" : "collected:logins.gapStays", {
                                        log: g.log,
                                        from: local(g.from_unix),
                                        to: local(g.to_unix),
                                        reason: g.reason,
                                    })}
                                </li>
                            ))}
                        </ul>
                    </Alert>
                )}
            </div>
        </Section>
    );
}

function columns(t: T, slug: string, hostID: string): ServerColumn<AuthEvent>[] {
    const { time, user, kind, remote, details, source } = authEventColumns(t);
    return [
        time,
        { ...kind, filter: { single: true, options: kindOptions(t) } },
        { ...user, filter: { single: true, mono: true, text: t("collected:facts.userName") } },
        { ...remote, filter: { single: true, mono: true, text: t("collected:logins.address") } },
        { ...details, filter: { chip: t("collected:logins.result"), single: true, more: true, options: resultOptions(t) } },
        { ...source, filter: { single: true, more: true, options: SOURCE_OPTIONS } },
        {
            id: "around",
            header: t("collected:logins.timeline"),
            actions: true,
            phone: "below",
            cell: (e) => <AroundLink icon slug={slug} hostID={hostID} at={e.ts_us / 1e6} failed={e.success === false} />,
        },
    ];
}

const FILTERS = ["kind", "user", "remote", "details", "source", "since", "until"] as const;

function Timeline({ projectID, hostID, active }: { projectID: string; hostID: string; active: boolean }) {
    const t = useT();
    const { slug } = useCurrentProject();
    const shown = useMemo(() => columns(t, slug, hostID), [t, slug, hostID]);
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
        <Section title={t("collected:logins.timeline")} aside={t("collected:logins.byClock")}>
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
                            {day("since", t("collected:logins.since"))}
                            {day("until", t("collected:logins.until"))}
                        </>
                    }
                    empty={
                        <StateView
                            state="empty"
                            title={t("collected:logins.none")}
                            description={t("collected:logins.noneWhy")}
                        />
                    }
                />
            </div>
        </Section>
    );
}
