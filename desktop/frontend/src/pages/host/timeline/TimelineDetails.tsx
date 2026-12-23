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
import { useShowMore } from "@/lib/queries/showMore";
import { formatSeconds } from "@/lib/time";
import ActivityDetail from "@/pages/activities/ActivityDetail";
import { kindOf } from "@/pages/alerts/kinds";

import ChangeDetails from "../changes/ChangeDetails";
import { text } from "../plugins/shared/details";
import HiddenValue from "../plugins/shared/HiddenValue";
import { NAME_HIDDEN, loginFrom } from "../plugins/sys-logins/authEventColumns";
import AroundLink from "./AroundLink";
import { type Entry, eventTime, titleOf, userOf } from "./timeline";
import { t } from "@/i18n";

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
                <SourceLink event={newest} slug={slug} hostID={hostID} />
            </div>
        </div>
    );
}

function Several({ entry }: { entry: Entry }) {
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
                        {!!e.login?.count && <span className="text-text-muted">{e.login.count} times</span>}
                    </li>
                ))}
            </ul>
            {remaining > 0 && <LoadMoreButton loading={false} onClick={more} label={`Show more (${remaining} more)`} />}
        </div>
    );
}

/** The user of an event; of one that failed the name may be a password. */
export const User = ({ event: e }: { event: TimelineEvent }) => (
    <HiddenValue value={userOf(e) ?? ""} why={e.login ? t(NAME_HIDDEN) : undefined} />
);

function One({ event: e, slug }: { event: TimelineEvent; slug: string }) {
    const when = { label: "When", value: eventTime(e) };
    if (e.change) {
        return (
            <div>
                <DataList items={[when, ...text("Owner", e.change.user && <Mono>{e.change.user}</Mono>)]} />
                <ChangeDetails change={e.change} slug={slug} />
            </div>
        );
    }
    if (e.activity) return <ActivityDetail item={e.activity} />;
    return <DataList items={[when, ...facts(e)]} />;
}

const mono = (label: string, value?: ReactNode) => text(label, value && <Mono>{value}</Mono>);

function facts(e: TimelineEvent): DataListItem[] {
    if (e.login) {
        const l = e.login;
        return [
            ...text("User", l.user && <User event={e} />),
            ...mono("As", l.target_user),
            ...mono("From", loginFrom(l)),
            ...mono("Terminal", l.tty),
            ...text("Method", l.method),
            ...mono("Key", l.key_fingerprint),
            ...text("Command", l.command && <HiddenValue value={l.command} />),
            ...mono("Directory", l.cwd),
            ...text("Reason", l.reason),
            ...text("Lasted", l.session && formatSeconds(l.session.seconds)),
            ...text("Times", l.count),
            ...text("Log", l.sources.join(", ")),
        ];
    }
    if (e.command) {
        const c = e.command;
        return [
            { label: "Command", value: <HiddenValue value={c.command} /> },
            ...mono("User", c.username),
            ...text("Shell", c.shell),
            ...mono("File", c.source_path),
        ];
    }
    if (e.connection) {
        const s = e.connection.session;
        return [
            { label: "Now", value: s.disconnected_at ? "Closed" : <Badge tone="success">live</Badge> },
            { label: "Connected", value: new Date(s.connected_at).toLocaleString() },
            ...text("Disconnected", s.disconnected_at && new Date(s.disconnected_at).toLocaleString()),
            ...mono("Address", s.remote_addr),
            ...mono("User", s.user),
            ...mono("Agent", s.version),
            ...mono("Ingress", s.ingress_addr),
            ...mono("Session ID", s.id),
        ];
    }
    const a = e.alert;
    if (!a) return [];
    return [
        ...text("Details", a.detail && <span className="whitespace-pre-line">{a.detail}</span>),
        { label: "Rule", value: a.rule_name },
        { label: "State", value: a.state },
        { label: "Last seen", value: new Date(a.last_seen_at_ms).toLocaleString() },
        { label: "Times", value: a.count.toLocaleString("en-US") },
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
        return { label: "Open in Logins", to: hostHref(slug, hostID, `logins?kind=${e.login.kind}&since=${day}&until=${day}`) };
    }
    if (e.command) {
        const user = e.command.username;
        return { label: "Open Command history", to: hostHref(slug, hostID, `history${user ? `?user=${encodeURIComponent(user)}` : ""}`) };
    }
    if (e.alert) {
        const kind = kindOf(e.alert.kind) && `&kind=${e.alert.kind}`;
        return { label: "Open in Alerts", to: projectHref(slug, `alerts?host_id=${hostID}${kind ?? ""}`) };
    }
    if (e.activity?.action.startsWith("terminal.")) {
        return { label: "Open the recordings of the host", to: projectHref(slug, `activity/recordings?host_id=${hostID}`) };
    }
    return undefined;
}
