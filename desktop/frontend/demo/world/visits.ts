// Who was on a host, when, and what they typed. The logins, the command history, the
// recordings and the activity of a host are all read from here.

import { ahead } from "./clock";
import { world } from "./current";
import type { Host } from "./host";
import type { Person } from "./people";
import { hash, hashOf } from "./random";
import { moments } from "./rhythm";
import { DAY, HOUR, OPENED } from "./time";

/** Seconds since the step before, what was typed, and what came back. */
export type Step = [after: number, command: string, output?: string];

export interface Visit {
    id: string;
    who: Person;
    at: number;
    end: number;
    /** A terminal of Platypus is a shell of root and is recorded; ssh is neither. */
    via: "platypus" | "ssh";
    port: number;
    title?: string;
    /** Why the connection ended, if it was not the person. */
    broken?: string;
    password?: boolean;
    steps: { at: number; command: string; output: string }[];
}

/** Logins that somebody tried without a right one, those within a moment as one. */
export interface Failure {
    at: number;
    ip: string;
    port: number;
    user: string;
    known: boolean;
    count: number;
}

export function visit(host: string, who: Person, at: number, via: Visit["via"], steps: Step[], more: Pick<Visit, "title" | "broken" | "password"> = {}): Visit {
    let time = at + 2;
    const timed = steps.map(([after, command, output = ""]) => ({ at: (time += after), command, output }));
    return { id: `${host}-${at}`, who, at, via, steps: timed, end: time + 4 + Math.floor(hashOf(host, at) * 40), port: 40_000 + Math.floor(hashOf(host, at, 1) * 20_000), ...more };
}

const ALWAYS = ["uptime", "df -h", "free -m", "sudo journalctl -p err -n 20", "ls -l", "sudo apt list --upgradable", "last -n 5", "top"];

/** Somebody looks at a host over ssh for some minutes. */
export function look({ facts, role }: Host, who: Person, at: number, pick: (n: number) => number): Visit {
    const pool = [...role.looks, ...ALWAYS];
    const list = facts.system.family === "rhel" ? "dnf check-update" : "apt list --upgradable";
    const steps = Array.from({ length: 2 + Math.floor(pick(14) * 4) }, (_, i): Step => [6 + Math.floor(pick(20 + i) * 95), pool[Math.floor(pick(40 + i) * pool.length)]!.replace("apt list --upgradable", list)]);
    return visit(facts.name, who, at, "ssh", steps);
}

/** What people look at on working days, over ssh. */
export function routine(host: Host): Visit[] {
    const { facts, seed, role } = host;
    const { clock, visitor } = world;
    const other = world.people.find((p) => p.account && p !== visitor) ?? visitor;
    const visits: Visit[] = [];
    for (let day = 45; day >= 1; day--) {
        const pick = (n: number) => hash(seed, day, n);
        if (!clock.isWorkday(day) || pick(1) > 0.3) continue;
        const who = pick(2) < (role.by ? 0.7 : 0.15) ? (role.by ?? other) : visitor;
        const at = Math.floor(clock.at(day, "08:40:00") + pick(3) * 9 * HOUR);
        if (at < Math.min(OPENED, facts.offlineSince ?? OPENED)) visits.push(look(host, who, at, pick));
    }
    return visits;
}

const GUESSED = ["root", "root", "root", "admin", "test", "", "support", "info", "ubuntu", "oracle", "postgres", "backup", "user", "guest"];
const REAL = new Set(["root", "deploy", "postgres", "backup"]);
/** A name that is tried: "" stands for the account of the visitor, which is on the website of the firm. */
const guessed = (n: number) => {
    const name = GUESSED[Math.floor(n * GUESSED.length)]!;
    return { user: name || world.visitor.account, known: !name || REAL.has(name) };
};

/** Of the last two nights: an address that tries passwords for hours. */
function guesses(host: Host): Failure[] {
    const offset = ahead(host.facts.place.timezone);
    return [2, 1].flatMap((night) => {
        const start = Math.floor((OPENED + offset) / DAY) * DAY - offset - (night - 1) * DAY + 1.1 * HOUR + hash(night, 1) * 900;
        const failures: Failure[] = [];
        for (let at = start, i = 0; i < 176; i++) {
            failures.push({ at: Math.floor(at), ip: "203.0.113.200", port: 30_000 + Math.floor(hash(night, i, 3) * 30_000), ...guessed(hash(night, i, 2)), count: 4 + Math.floor(hash(night, i, 4) * 8) });
            at += 45 + hash(night, i, 5) * 55;
        }
        return failures.filter((f) => f.at < OPENED);
    });
}

/** What every address on the internet gets now and then. */
export const noise = ({ role, seed }: Host, from: number, to: number): Failure[] =>
    !role.open ? [] : [...moments(from, to, HOUR, seed + 6000)].map(([at, pick]) => ({ at, ip: `203.0.113.${60 + Math.floor(pick(63) * 190)}`, port: 30_000 + Math.floor(pick(64) * 30_000), ...guessed(pick(61)), count: 1 }));

export const failuresOn = (host: Host): Failure[] => [...(host.facts.passwordsSince ? guesses(host) : []), ...noise(host, OPENED - 29 * DAY, OPENED)].sort((a, b) => a.at - b.at);
