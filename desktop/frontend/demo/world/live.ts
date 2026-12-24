// What goes on while the page is open: programs write their logs, people come and go.
// All of it follows from the time, so there is no clock of its own: whoever reads asks for
// what has happened since the last time, and a page that nobody looks at does nothing.

import { ahead } from "./clock";
import type { ProjectData, Talk } from "./contract";
import { world } from "./current";
import type { Host, LogLine } from "./host";
import type { Person } from "./people";
import { hashOf } from "./random";
import { moments } from "./rhythm";
import { DAY, HOUR, MINUTE, OPENED, stamp } from "./time";
import { type Failure, type Visit, look, noise } from "./visits";

/** The logs of the programs begin so long before the page was opened. */
export const TOLD = 3 * HOUR;
/** Of a program that writes much, not more lines than these at once. */
const MOST = 400;

/** What a colleague does: a look at a host over ssh, or at the pages of Platypus. */
export interface DropIn {
    who: Person;
    at: number;
    host: string;
    visit?: (host: Host) => Visit;
    pick: (n: number) => number;
}

/** More of them while the office works. The visitor of the page is none of them. */
export function dropIns({ id, people, hosts }: ProjectData, from: number, to: number): DropIn[] {
    const others = people.filter((p) => p !== world.visitor);
    return [...moments(from, to, 9 * MINUTE, hashOf(id) * 1e9)].flatMap(([at, pick]) => {
        const hour = ((at + ahead(world.clock.timezone)) % DAY) / HOUR;
        const works = world.clock.isWorkday(0) && hour > 8 && hour < 18;
        const host = hosts[Math.floor(pick(2) * hosts.length)]!;
        const who = others[Math.floor(pick(3) * others.length)];
        if (!who || pick(1) > (works ? 0.75 : 0.25) || host.offlineSince !== undefined) return [];
        return [{ who, at, host: host.name, pick, ...(who.account && pick(4) < 0.6 && { visit: (h: Host) => look(h, who, at, pick) }) }];
    });
}

const cameAndLeft = ({ sshd: unit }: Host, { who, port, at, end, password }: Visit): LogLine[] => [
    { at, unit, message: `Accepted ${password ? "password" : "publickey"} for ${who.account} from ${who.ip} port ${port} ssh2${password ? "" : `: ED25519 ${who.key}`}`, priority: 6 },
    { at: end, unit, message: `pam_unix(sshd:session): session closed for user ${who.account}`, priority: 6 },
];
const refused = ({ sshd: unit }: Host, { user, known, ip, port, at }: Failure): LogLine => ({ at, unit, message: `Failed password for ${known ? "" : "invalid user "}${user} from ${ip} port ${port} ssh2`, priority: 6 });

/** What sshd wrote about those who came before. */
export const sshLog = (h: Host): LogLine[] => [...h.visits.filter((v) => v.via === "ssh").flatMap((v) => cameAndLeft(h, v)), ...h.failures.map((f) => refused(h, f))];

function visitors(h: Host, from: number, to: number): LogLine[] {
    const came = dropIns(h.project, from - HOUR, to).filter((d) => d.host === h.facts.name && d.visit).map((d) => d.visit!(h));
    // Who was there is known when they leave; that somebody came is in the log at once.
    for (const v of came.filter((one) => one.end > from && one.end <= to)) {
        h.visits.push(v);
        h.files.append(`/home/${v.who.account}/.bash_history`, v.steps.map((s) => `#${s.at}\n${s.command}\n`).join(""), v.end);
    }
    return came.flatMap((v) => cameAndLeft(h, v)).filter((l) => l.at > from && l.at <= to);
}

function failures(h: Host, from: number, to: number): LogLine[] {
    const tried = noise(h, Math.max(from, OPENED), to);
    h.failures.push(...tried);
    return tried.map((f) => refused(h, f));
}

/** The lines of the programs that run, each where that program writes them. */
function talk(h: Host, from: number, to: number): LogLine[] {
    const journal: LogLine[] = [];
    for (const [i, t] of [...(h.role.talks ?? []), hourly(h)].entries()) {
        const container = h.containers.find((c) => c.name === t.by);
        const service = h.service(t.by);
        const runs = container?.state === "running" ? container : service?.state === "active" ? service : undefined;
        if (!runs) continue;
        const begin = Math.max(from, runs.since, to - MOST * t.every);
        const lines = [...moments(begin, to, t.every, h.seed * 100 + i, t.after)]
            .filter(([at, pick]) => t.steady || pick(0) < h.activity(at) / 2)
            .map(([at, pick]): LogLine => ({ at, unit: service?.name ?? "", message: t.say({ at, pick, host: h }), priority: t.priority ?? 6 }));
        if (lines.length === 0) continue;
        if (t.file) h.files.append(t.file, lines.map((l) => `${l.message}\n`).join(""), lines.at(-1)!.at);
        else if (container) container.log = [...(container.log ?? []), ...lines];
        else journal.push(...lines);
    }
    return journal;
}

/** Every distribution has this job, at 17 minutes past the hour. */
const hourly = ({ facts }: Host): Talk => ({ by: facts.system.family === "rhel" ? "crond" : "cron", every: HOUR, after: 17 * MINUTE + 1, steady: true, say: () => "(root) CMD (cd / && run-parts --report /etc/cron.hourly)" });

/** Brings hosts to a time. */
export function catchUp(hosts: Host[], to: number) {
    for (const h of hosts) {
        const until = Math.min(to, h.facts.offlineSince ?? to);
        // A page that was hidden for a day does not get all of it.
        const from = Math.max(h.toldUntil, until - TOLD);
        if (until <= from) continue;
        h.toldUntil = until;
        const lines = [...talk(h, from, until), ...visitors(h, from, until), ...failures(h, from, until)].sort((a, b) => a.at - b.at);
        for (const l of lines) h.log(l.unit, l.message, l.priority, l.at);
    }
}

/** A line of the journal as text, as journalctl and /var/log/syslog have it. */
export const asText = (h: Host, l: LogLine) => `${stamp(l.at)} ${h.facts.name} ${l.unit.replace(/\.service$/, "")}: ${l.message}\n`;
