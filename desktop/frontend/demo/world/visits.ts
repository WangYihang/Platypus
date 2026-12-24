// Who was on a host, when, and what they typed. The logins, the command history, the
// recordings and the activity of a host are all read from here.

import { ahead, clock } from "./clock";
import type { Host } from "./host";
import { ADA, BEN, type Person } from "./people";
import { hash, hashOf } from "./random";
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

const LOOKS: Record<string, string[]> = {
    web: ["docker ps", "docker logs --tail 50 shop", "sudo nginx -t", "tail -n 40 /var/log/nginx/error.log", "curl -sI http://127.0.0.1:3000/", "sudo systemctl reload nginx"],
    api: ["docker ps", "docker logs --since 10m orders", "docker logs --tail 100 worker", "docker stats --no-stream", "cat /srv/api/compose.yaml", "curl -s http://127.0.0.1:8080/health"],
    db: ["sudo -u postgres psql -c 'select count(*) from pg_stat_activity'", "sudo -u postgres psql -l", "df -h /var/lib/postgresql", "sudo tail -n 50 /var/log/postgresql/postgresql-17-main.log"],
    cache: ["valkey-cli info memory", "valkey-cli dbsize", "sudo systemctl status valkey-server"],
    queue: ["curl -s http://127.0.0.1:8222/jsz", "sudo systemctl status nats-server", "sudo journalctl -u nats-server -n 30"],
    files: ["sudo smbstatus -b", "ls -l /srv/share/projects", "df -h /srv", "ls /srv/backup/nightly"],
    mail: ["mailq", "sudo tail -n 60 /var/log/maillog", "sudo postqueue -p", "sudo doveadm who"],
    metrics: ["promtool check config /etc/prometheus/prometheus.yml", "du -sh /var/lib/prometheus", "sudo systemctl reload prometheus"],
    ci: ["ls -lt builds", "sudo systemctl status ci-runner", "docker system df", "du -sh builds/cache"],
    edge: ["sudo haproxy -c -f /etc/haproxy/haproxy.cfg", "echo 'show stat' | sudo socat stdio /run/haproxy/admin.sock", "sudo systemctl reload haproxy"],
    pickup: ["lpstat -p", "sudo systemctl restart cups", "vcgencmd measure_temp"],
};
const ALWAYS = ["uptime", "df -h", "free -m", "sudo journalctl -p err -n 20", "ls -l", "sudo apt list --upgradable", "last -n 5", "top"];

/** What ada and ben look at on working days, over ssh. */
export function routine({ facts, seed }: Host): Visit[] {
    const pool = [...LOOKS[facts.role]!, ...ALWAYS];
    const visits: Visit[] = [];
    for (let day = 45; day >= 1; day--) {
        const noon = clock(day, "12:00:00");
        const weekday = new Date(noon * 1000).getUTCDay();
        const pick = (n: number) => hash(seed, day, n);
        if (weekday % 6 === 0 || pick(1) > 0.3) continue;
        const who = pick(2) < (["web", "api", "ci"].includes(facts.role) ? 0.7 : 0.15) ? BEN : ADA;
        const at = Math.floor(clock(day, "08:40:00") + pick(3) * 9 * HOUR);
        const steps = Array.from({ length: 2 + Math.floor(pick(4) * 4) }, (_, i): Step => [6 + Math.floor(pick(20 + i) * 95), pool[Math.floor(pick(40 + i) * pool.length)]!.replace("apt list --upgradable", facts.system.family === "rhel" ? "dnf check-update" : "apt list --upgradable")]);
        if (at < Math.min(OPENED, facts.offlineSince ?? OPENED)) visits.push(visit(facts.name, who, at, "ssh", steps));
    }
    return visits;
}

const GUESSED = ["root", "root", "root", "admin", "test", "ada", "support", "info", "ubuntu", "oracle", "postgres", "backup", "user", "guest"];
const REAL = new Set(["root", "ada", "deploy", "postgres", "backup"]);

/** Of the last two nights: an address that tries passwords for hours. */
function guesses(host: Host): Failure[] {
    const offset = ahead(host.facts.place.timezone);
    return [2, 1].flatMap((night) => {
        const start = Math.floor((OPENED + offset) / DAY) * DAY - offset - (night - 1) * DAY + 1.1 * HOUR + hash(night, 1) * 900;
        const failures: Failure[] = [];
        for (let at = start, i = 0; i < 176; i++) {
            const user = GUESSED[Math.floor(hash(night, i, 2) * GUESSED.length)]!;
            failures.push({ at: Math.floor(at), ip: "203.0.113.200", port: 30_000 + Math.floor(hash(night, i, 3) * 30_000), user, known: REAL.has(user), count: 4 + Math.floor(hash(night, i, 4) * 8) });
            at += 45 + hash(night, i, 5) * 55;
        }
        return failures.filter((f) => f.at < OPENED);
    });
}

const OPEN_TO_ALL = new Set(["web", "edge", "mail"]);

/** What every address on the internet gets now and then. */
function noise({ facts, seed }: Host): Failure[] {
    if (!OPEN_TO_ALL.has(facts.role)) return [];
    const count = 26 + Math.floor(hash(seed, 60) * 30);
    return Array.from({ length: count }, (_, i): Failure => {
        const user = GUESSED[Math.floor(hash(seed, i, 61) * GUESSED.length)]!;
        return { at: Math.floor(OPENED - 1200 - hash(seed, i, 62) * 29 * DAY), ip: `203.0.113.${60 + Math.floor(hash(seed, i, 63) * 190)}`, port: 30_000 + Math.floor(hash(seed, i, 64) * 30_000), user, known: REAL.has(user), count: 1 };
    });
}

export const failuresOn = (host: Host): Failure[] => [...(host.facts.role === "mail" ? guesses(host) : []), ...noise(host)].sort((a, b) => a.at - b.at);
