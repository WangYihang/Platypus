import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import { DAY, iso, now } from "../world/time";
import { readAgain } from "./audits";
import { chosenHosts, lets, page, within } from "./pages";
import { HOST, P, type Routes, hostOf } from "./server";

type Event = api.AuthEventView;

/** How far back the journal of a host goes. */
export const KEPT = 29 * DAY;

function eventsOf(h: Host): Event[] {
    const on = { host_id: h.id, hostname: h.facts.name };
    const ofVisits = h.visits.filter((v) => v.via === "ssh").flatMap((v): Event[] => [
        {
            ...on, id: `login-${v.id}`, kind: "login", ts_us: v.at * 1e6, user: v.who.account, user_known: true, success: true, remote_ip: v.who.ip, remote_port: v.port, tty: "pts/0", service: "sshd", sources: ["journal", "wtmp"],
            ...(v.password ? { method: "password" } : { method: "publickey", key_fingerprint: v.who.key, key_type: "ED25519" }), session: { end: "logout", ended_us: v.end * 1e6, seconds: v.end - v.at },
        },
        ...v.steps.filter((s) => s.command.startsWith("sudo ")).map((s, i): Event => ({
            ...on, id: `sudo-${v.id}-${i}`, kind: "sudo", ts_us: s.at * 1e6, user: v.who.account, user_known: true, target_user: /-u (\w+)/.exec(s.command)?.[1] ?? "root", success: true, tty: "pts/0", cwd: `/home/${v.who.account}`,
            command: `/usr/bin/${s.command.replace(/^sudo (-u \w+ )?/, "")}`, sources: ["journal"],
        })),
    ]);
    const failed = h.failures.map((f): Event => ({
        ...on, id: `failed-${f.at}-${f.port}`, kind: f.known ? "login_failed" : "invalid_user", ts_us: f.at * 1e6, user: f.user, user_known: f.known, success: false, remote_ip: f.ip, remote_port: f.port, method: "password", service: "sshd",
        sources: ["journal", "btmp"], ...(f.count > 1 && { count: f.count }),
    }));
    const boot: Event = { ...on, id: `boot-${h.facts.bootedAt}`, kind: "boot", ts_us: h.facts.bootedAt * 1e6, sources: ["wtmp"] };
    return [...ofVisits, ...failed, boot].filter((e) => e.ts_us / 1e6 > now() - KEPT).sort((a, b) => b.ts_us - a.ts_us);
}

const known = new Map<string, { size: number; events: Event[] }>();
/** The logins of a host, the newest first. */
export function logins(h: Host): Event[] {
    const size = h.visits.length + h.failures.length;
    if (known.get(h.id)?.size !== size) known.set(h.id, { size, events: eventsOf(h) });
    return known.get(h.id)!.events;
}

function search(all: Event[], query: URLSearchParams) {
    const text = (name: string, ...of: (string | undefined)[]) => of.some((v) => v?.toLowerCase().includes((query.get(name) ?? "").trim().toLowerCase())) || !query.get(name);
    const found = all.filter(
        (e) =>
            lets(query, "kind", e.kind) && text("user", e.user, e.target_user) && text("remote", e.remote_ip) && lets(query, "source", ...e.sources) && text("fingerprint", e.key_fingerprint) &&
            (!query.get("result") || (query.get("result") === "success") === e.success) && within(query, e.ts_us / 1e6),
    );
    const { items, next_cursor } = page(found, query);
    return { events: items, next_cursor, names_hidden: false, redaction: "none" as const };
}

function coverage(h: Host): api.AuthCoverageView {
    const from = now() - KEPT;
    const [journal, last] = ["/var/log/journal", h.lastSeen() - 30];
    return {
        complete_from_unix: from, complete_to_unix: last,
        sources: [["journal", journal], ["wtmp", "/var/log/wtmp"], ["btmp", "/var/log/btmp"]].map(([source, path]) => ({ source: source!, path: path!, available: true, complete_from_unix: from, covers_from_unix: from, read_at_unix: last })),
    };
}

const times = (e: Event) => e.count ?? 1;
const add = (all: Event[]) => all.reduce((sum, e) => sum + times(e), 0);

function tally(all: Event[], of: (e: Event) => string): api.AuthTally[] {
    return [...Map.groupBy(all, of)].map(([value, events]) => ({ value, failures: add(events), last_us: events[0]!.ts_us })).sort((a, b) => b.failures - a.failures).slice(0, 10);
}

const counts = (all: Event[]) => Object.fromEntries([...Map.groupBy(all, (e) => e.kind)].map(([kind, events]) => [kind, add(events)]));

function summary(h: Host): api.AuthEventsSummary {
    const all = logins(h);
    const failed = all.filter((e) => e.success === false);
    const last = new Map(all.filter((e) => e.kind === "login").reverse().map((e) => [e.user!, { user: e.user!, ts_us: e.ts_us, tty: e.tty, remote_ip: e.remote_ip }]));
    return {
        host_id: h.id, since_unix: now() - KEPT, counts: counts(all), coverage: coverage(h), names_hidden: false, sessions: [], sessions_at_unix: h.lastSeen() - 30,
        days: [...Map.groupBy(all, (e) => iso(e.ts_us / 1e6).slice(0, 10))].map(([day, events]) => ({ day, counts: counts(events) })).reverse(),
        last_logins: [...last.values()].sort((a, b) => b.ts_us - a.ts_us), top_failed_remotes: tally(failed, (e) => e.remote_ip!), top_failed_users: tally(failed, (e) => e.user!),
    };
}

export const loginRoutes: Routes = {
    [`GET ${HOST}/auth-events`]: (c): api.HostAuthEvents => ({ host_id: hostOf(c).id, coverage: coverage(hostOf(c)), ...search(logins(hostOf(c)), c.query) }),
    [`GET ${HOST}/auth-events/summary`]: (c) => summary(hostOf(c)),
    [`POST ${HOST}/auth-events/refresh`]: readAgain,
    [`GET ${P}/inventory/auth-events/search`]: ({ at, query }): api.AuthEventSearchResult => {
        return search(chosenHosts({ at, query }).flatMap(logins).sort((a, b) => b.ts_us - a.ts_us), query);
    },
};
