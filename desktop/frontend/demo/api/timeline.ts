import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { DAY, now } from "../world/time";
import { activitiesOn } from "./activities";
import { current } from "./alerts";
import { inventoryChanges } from "./changes";
import { typedOn } from "./history";
import { KEPT, logins } from "./logins";
import { has, lets, page } from "./pages";
import { HOST, type Routes, hostOf } from "./server";
import { sessions } from "./sessions";

type Source = api.TimelineRow["source"];

const NEEDS: Record<Source, string> = {
    changes: "inventory:read", logins: "inventory:history", failed_logins: "inventory:history", commands: "inventory:history", connections: "hosts:read", alerts: "hosts:read", platypus: "activity:read",
};

/** A row with what the filters look at. */
interface Entry {
    row: api.TimelineRow;
    text: string;
    user?: string;
    severity?: string;
}

const microseconds = (iso: string) => Date.parse(iso) * 1000;

/** Everything that happened on a host, from all the pages that have a part of it. */
function entries(h: Host): Entry[] {
    const row = (source: Source, at_us: number, more: Partial<api.TimelineRow>): api.TimelineRow => ({ source, at_us, time: "occurred", clock: "server", ...more });
    return [
        ...inventoryChanges(h).map((c): Entry => ({ row: row("changes", c.seen_at_unix * 1e6, { time: "seen", after_us: c.after_at_unix! * 1e6, change: c }), text: `${c.title} ${c.place}`, user: c.user, severity: c.severity })),
        ...logins(h).map((l): Entry => ({ row: row(l.success === false ? "failed_logins" : "logins", l.ts_us, { clock: "host", login: l }), text: `${l.kind} ${l.remote_ip ?? ""} ${l.command ?? ""}`, user: l.user })),
        ...typedOn(h).map((command): Entry => ({ row: row("commands", command.occurred_at_unix! * 1e6, { clock: "host", command }), text: command.command, user: command.username })),
        ...sessions.filter((s) => s.host_id === h.id).flatMap((session): Entry[] => {
            const connection = (online: boolean, at: string) => ({ row: row("connections", microseconds(at), { connection: { online, session } }), text: session.remote_addr ?? "" });
            return [connection(true, session.connected_at), ...(session.disconnected_at ? [connection(false, session.disconnected_at)] : [])];
        }),
        ...current(h.project.id).filter((a) => a.host_id === h.id).map((alert): Entry => ({ row: row("alerts", alert.opened_at_ms * 1000, { alert }), text: alert.title, severity: alert.severity })),
        ...activitiesOn(h).map((activity): Entry => ({ row: row("platypus", microseconds(activity.at), { activity }), text: `${activity.action} ${JSON.stringify(activity.meta)}`, user: activity.actor_name })),
    ];
}

function timeline(h: Host, query: URLSearchParams): api.HostTimeline {
    const chosen = query.getAll("source");
    const shown = (source: string) => (chosen.length > 0 ? chosen.includes(source) : source !== "failed_logins");
    const [since, until] = ["since", "until"].map((name) => (Number(query.get(name)) || 0) * 1e6);
    const changes = query.has("kind") || query.has("change");
    const all = entries(h).filter(({ row, text, user, severity }) =>
        shown(row.source) && row.at_us >= since! && (!until || row.at_us < until) && has(query, text) && lets(query, "user", user) && lets(query, "severity", severity) &&
        (!changes || (lets(query, "kind", row.change?.kind) && lets(query, "change", row.change?.change))));
    const { items, next_cursor } = page(all.sort((a, b) => b.row.at_us - a.row.at_us), query);
    const from = Math.floor(now() - KEPT);
    return {
        host_id: h.id, redaction: "none", events: items.map((e) => e.row), next_cursor,
        sources: Object.entries(NEEDS).map(([source, needs]) => ({ source: source as Source, needs, allowed: true, shown: shown(source), since_us: (source === "changes" ? now() - 90 * DAY : from) * 1e6 })),
    };
}

export const timelineRoutes: Routes = { [`GET ${HOST}/timeline`]: (c) => timeline(hostOf(c), c.query) };
