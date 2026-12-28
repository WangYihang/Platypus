import dayjs from "dayjs";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";

import DataList, { type DataListItem } from "@/components/DataList";
import LoadMoreButton from "@/components/LoadMoreButton";
import Mono from "@/components/Mono";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { hostHref, projectHref } from "@/layout/nav";
import type { TimelineEvent } from "@/lib/api";
import { written } from "@/lib/nouns";
import { ruleName, sentences } from "@/lib/sentence";
import { useShowMore } from "@/lib/queries/showMore";
import { formatSeconds } from "@/lib/time";
import ActivityDetail from "@/pages/activities/ActivityDetail";
import { kindOf } from "@/pages/alerts/kinds";
import { failedPlugin, roundOf } from "@/preparation/event";
import { logHost, useTerminals } from "@/terminal/terminals";

import ChangeDetails from "../changes/ChangeDetails";
import { useHostContext } from "../HostContext";
import { text } from "../plugins/shared/details";
import HiddenValue from "../plugins/shared/HiddenValue";
import { NAME_HIDDEN, loginFrom, sumText } from "../plugins/sys-logins/authEventColumns";
import AroundLink from "./AroundLink";
import { type Entry, eventTime, titleOf, userOf } from "./timeline";
import { locale, t, useT, word } from "@/i18n";

interface Props {
    entry: Entry;
    slug: string;
    hostID: string;
}

// TimelineDetails is a row of the timeline in full, with the way to the page
// of its source: an event, or the list of those the row stands for.
export default function TimelineDetails({ entry, slug, hostID }: Props) {
    const [newest] = entry.events;
    return (
        <div className="grid gap-4">
            {entry.events.length > 1 ? <Several entry={entry} /> : <One event={newest} slug={slug} />}
            <div className="flex flex-wrap gap-2">
                <AroundLink slug={slug} hostID={hostID} at={newest.at_us / 1e6} failed={newest.source === "failed_logins"} />
                <LogButton event={newest} />
                <SourceLink event={newest} slug={slug} hostID={hostID} />
            </div>
        </div>
    );
}

/** Opens the log of the preparation that the entry is of. */
function LogButton({ event: { activity } }: { event: TimelineEvent }) {
    const t = useT();
    const { host, access } = useHostContext();
    const showLog = useTerminals((s) => s.showLog);
    const round = activity && roundOf(activity);
    if (!round || !access.can("plugins:read")) return null;
    return (
        <Button size="sm" variant="outline" onClick={() => showLog({ host: logHost(host), channel: failedPlugin(activity), round })}>
            {t("prepare:log")}
        </Button>
    );
}

function Several({ entry }: { entry: Entry }) {
    const t = useT();
    const { visible, remaining, more } = useShowMore(entry.events, entry.id, 50);
    return (
        <div>
            <ul className="grid gap-1 text-sm">
                {visible.map((e, i) => (
                    <li key={i} className="flex flex-wrap gap-x-3">
                        <span className="text-text-secondary tabular-nums" title={eventTime(e)}>
                            {dayjs(e.at_us / 1000).format("HH:mm:ss")}
                        </span>
                        <span className="min-w-0 wrap-anywhere">{titleOf(e)}</span>
                        {userOf(e) && <User event={e} />}
                        {!!e.login?.count && <span className="text-text-muted">{t("host:timeline.nTimes", { count: e.login.count })}</span>}
                        {!!e.login?.sum_from_us && <span className="text-text-muted">{sumText(t, e.login)}</span>}
                    </li>
                ))}
            </ul>
            {remaining > 0 && <LoadMoreButton loading={false} onClick={more} label={t("common:table.showMore", { n: remaining })} />}
        </div>
    );
}

/** The user of an event; of one that failed the name may be a password. */
export const User = ({ event: e }: { event: TimelineEvent }) => (
    <HiddenValue value={userOf(e) ?? ""} why={e.login ? t(NAME_HIDDEN) : undefined} />
);

function One({ event: e, slug }: { event: TimelineEvent; slug: string }) {
    const t = useT();
    const when = { label: t("host:timeline.fact.when"), value: eventTime(e) };
    if (e.change) {
        return (
            <div>
                <DataList items={[when, ...text(t("host:timeline.fact.owner"), e.change.user && <Mono>{e.change.user}</Mono>)]} />
                <ChangeDetails change={e.change} slug={slug} />
            </div>
        );
    }
    if (e.activity) return <ActivityDetail item={e.activity} withAction />;
    return <DataList items={[when, ...facts(e)]} />;
}

const mono = (label: string, value?: ReactNode) => text(label, value && <Mono>{value}</Mono>);

function facts(e: TimelineEvent): DataListItem[] {
    if (e.login) {
        const l = e.login;
        return [
            ...text(t("host:timeline.fact.user"), l.user && <User event={e} />),
            ...mono(t("host:timeline.fact.targetUser"), l.target_user),
            ...mono(t("host:timeline.fact.from"), loginFrom(l)),
            ...mono(t("host:timeline.fact.terminal"), l.tty),
            ...text(t("host:timeline.fact.method"), l.method),
            ...mono(t("host:timeline.fact.key"), l.key_fingerprint),
            ...text(t("host:timeline.fact.command"), l.command && <HiddenValue value={l.command} />),
            ...mono(t("host:timeline.fact.directory"), l.cwd),
            ...text(t("host:timeline.fact.reason"), l.reason),
            ...text(t("host:timeline.fact.lasted"), l.session && formatSeconds(l.session.seconds)),
            ...text(t("host:timeline.fact.times"), l.count),
            ...text(t("host:timeline.fact.sum"), sumText(t, l)),
            ...text(t("host:timeline.fact.log"), l.sources.join(", ")),
        ];
    }
    if (e.command) {
        const c = e.command;
        return [
            { label: t("host:timeline.fact.command"), value: <HiddenValue value={c.command} /> },
            ...mono(t("host:timeline.fact.user"), c.username),
            ...text(t("host:timeline.fact.shell"), c.shell),
            ...mono(t("host:timeline.fact.file"), c.source_path),
        ];
    }
    if (e.connection) {
        const s = e.connection.session;
        return [
            { label: t("host:timeline.fact.now"), value: s.disconnected_at ? t("host:timeline.closed") : <Badge tone="success">{t("host:timeline.live")}</Badge> },
            { label: t("host:timeline.fact.connected"), value: new Date(s.connected_at).toLocaleString(locale()) },
            ...text(t("host:timeline.fact.disconnected"), s.disconnected_at && new Date(s.disconnected_at).toLocaleString(locale())),
            ...mono(t("host:timeline.fact.address"), s.remote_addr),
            ...mono(t("host:timeline.fact.user"), s.user),
            ...mono(t("host:timeline.fact.agent"), s.version),
            ...mono(t("host:timeline.fact.ingress"), s.ingress_addr),
            ...mono(t("host:timeline.fact.sessionID"), s.id),
        ];
    }
    const a = e.alert;
    if (!a) return [];
    return [
        ...text(t("host:timeline.fact.details"), a.detail && <span className="whitespace-pre-line">{sentences(a.detail, a.texts?.detail)}</span>),
        { label: t("host:timeline.fact.rule"), value: ruleName(a.kind, a.rule_name, a.default_name) },
        { label: t("host:timeline.fact.state"), value: word("host:timeline.alertState", a.state) },
        { label: t("host:timeline.fact.lastSeen"), value: new Date(a.last_seen_at_ms).toLocaleString(locale()) },
        { label: t("host:timeline.fact.times"), value: written(a.count) },
    ];
}

// SourceLink leads to the page that has more of the source: only what the
// timeline does not show itself.
function SourceLink({ event: e, slug, hostID }: { event: TimelineEvent; slug: string; hostID: string }) {
    const link = sourceOf(e, slug, hostID);
    if (!link) return null;
    return (
        <Button asChild size="sm" variant="outline">
            <Link to={link.to}>{link.label}</Link>
        </Button>
    );
}

function sourceOf(e: TimelineEvent, slug: string, hostID: string) {
    if (e.login) {
        // The page of the logins filters by days in UTC.
        const day = new Date(e.at_us / 1000).toISOString().slice(0, 10);
        return { label: t("host:timeline.open.logins"), to: hostHref(slug, hostID, `logins?kind=${e.login.kind}&since=${day}&until=${day}`) };
    }
    if (e.command) {
        const user = e.command.username;
        return { label: t("host:timeline.open.history"), to: hostHref(slug, hostID, `history${user ? `?user=${encodeURIComponent(user)}` : ""}`) };
    }
    if (e.alert) {
        const kind = kindOf(e.alert.kind) && `&kind=${e.alert.kind}`;
        return { label: t("host:timeline.open.alerts"), to: projectHref(slug, `alerts?host_id=${hostID}${kind ?? ""}`) };
    }
    if (e.activity?.action.startsWith("terminal.")) {
        return { label: t("host:timeline.open.recordings"), to: projectHref(slug, `activity/recordings?host_id=${hostID}`) };
    }
    return undefined;
}
