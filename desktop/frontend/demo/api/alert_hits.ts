import type * as api from "@/lib/api/schema.gen";
import type { AlertKind, Severity } from "@/lib/api";

import type { Host } from "../world/host";
import { outside } from "../world/paths";
import { DAY, HOUR, MINUTE, OPENED, iso, now } from "../world/time";
import { backupProblems } from "./backups";
import { failedServices } from "./collected";
import { changesOf } from "./file_integrity";
import { forecasts } from "./forecast";
import { hardwareProblems } from "./hardware";
import { latestFindings } from "./scans";

/** How often the agents collect, which is how late an alert may be. */
export const SCALE = { collected: HOUR };

/** What a rule finds on a host. The id stays the same as long as it is true. */
export interface Hit {
    id: string;
    since: number;
    title: string;
    detail: string;
    texts: api.AlertTexts;
    severity?: Severity;
    count?: number;
}

const ORDER: Severity[] = ["critical", "high", "medium", "low", "info"];
const atLeast = (severity: Severity, min: Severity = "info") => ORDER.indexOf(severity) <= ORDER.indexOf(min);
const say = (code: string, values: Record<string, string> = {}): api.Sentence[] => [{ code, values }];
const time = (unix: number) => iso(unix).slice(0, 16).replace("T", " ") + " UTC";

const BACKUP_TITLES: Record<NonNullable<api.Backup["problem"]>, string> = { backup_missing: "Backup missing", backup_old: "Backup too old", backup_empty: "Backup empty or too small", backup_small: "Backup much smaller than before" };

type Finder = (h: Host, params: api.Params) => Hit[];

const usage: Finder = (h, { metric = "disk", limit_percent: limit = 90, high_min = 15 }) => {
    const texts = (code: string, values: Record<string, string>, since: number): api.AlertTexts => ({ title: say(code, values), detail: say("usage_since", { limit: String(limit), minutes: String(high_min), time: time(since) }) });
    const detail = (since: number) => `At ${limit}% or more for ${high_min} min, up to ${time(since)}.`;
    if (metric === "disk") {
        return h.files.disks.flatMap((disk) => {
            const [used, mount] = [h.files.used(disk), outside(disk.mountpoint)];
            const percent = ((used / disk.total) * 100).toFixed(0);
            if (Number(percent) < limit) return [];
            // As the curve of the disk has it.
            let since = OPENED;
            while (OPENED - since < 90 * DAY && h.files.usedAt(disk, since, used) >= (disk.total * limit) / 100) since -= 15 * MINUTE;
            const values = { disk: mount, percent };
            return [{ id: mount, since, title: `Disk ${mount} is ${percent}% full`, detail: detail(since), texts: texts("disk_full", values, since) }];
        });
    }
    // It counts only what has been high all that time.
    const least = (read: (at: number) => number) => Math.min(...Array.from({ length: high_min }, (_, i) => read(now() - i * MINUTE)));
    const used = metric === "cpu" ? least((at) => h.cpuPercent(at)) : metric === "memory" ? (least((at) => h.memoryUsed(at)) / h.facts.memory) * 100 : 0;
    if (!h.online || used < limit) return [];
    const [since, percent] = [now() - high_min * 60, used.toFixed(0)];
    return [{ id: metric, since, title: `${metric === "cpu" ? `CPU is ${percent}% busy` : `Memory is ${percent}% used`}`, detail: detail(since), texts: texts(metric === "cpu" ? "cpu_busy" : "memory_used", { percent }, since) }];
};

/** The part of a problem that is wrong, and what it says about it. */
const problem = (finding: string, title: string, name: string, detail: string) => ({ title: `${title}: ${name}`, detail: `${detail}.`, texts: { title: say("problem_of", { finding, name }), detail: say("problem_detail", { detail }) } });

const failures: Finder = (h, { failures: least = 50, window_min = 10 }) => {
    const all = h.failures.filter((f) => f.at > now() - 2 * DAY);
    let [most, last] = [0, 0];
    for (let from = 0, to = 0, sum = 0; to < all.length; to++) {
        sum += all[to]!.count;
        while (all[to]!.at - all[from]!.at > window_min * 60) sum -= all[from++]!.count;
        if (sum > most) [most, last] = [sum, all[to]!.at];
    }
    if (most < least) return [];
    const addresses = all.find((f) => f.at === last)!.ip;
    return [{
        id: "logins", since: Math.min(now(), last + 4 * MINUTE), count: 2, title: `${most} failed logins within ${window_min} minutes`, detail: `The last of them was at ${time(last)} by the host's clock. Busiest addresses: ${addresses}.`,
        texts: { title: say("logins_failed", { count: String(most), minutes: String(window_min) }), detail: [...say("last_failed_at", { time: time(last) }), ...say("busiest", { addresses })] },
    }];
};

/** The server looks once a day. A disk that is nearly full has an alert of the other rule. */
const filling: Finder = (h, { within_days = 7 }) =>
    forecasts(h).filter((f) => f.days <= within_days && f.used_percent < 90).map((f) => {
        const [percent, points] = [f.used_percent.toFixed(0), f.growth_per_day.toFixed(1)];
        return {
            id: f.mountpoint, since: Math.floor(OPENED / DAY) * DAY + 31 * MINUTE, title: `Disk ${f.mountpoint} will be full around ${f.full_on}`,
            detail: `${percent}% used, and ${points} percentage points more each day over the last 17 days.`,
            texts: { title: say("disk_filling", { disk: f.mountpoint, date: f.full_on }), detail: say("disk_growth", { percent, points, days: "17" }) },
        };
    });

const FINDERS: Partial<Record<AlertKind, Finder>> = {
    usage_high: usage,
    disk_filling: filling,
    login_failures: failures,
    service_failed: (h) => failedServices(h).map((s) => ({ id: s.name, since: s.since + 5 * MINUTE, ...problem("services.service_failed", "Service failed", s.name, `exit code ${s.exitCode}`) })),
    host_offline: (h, { offline_min = 15 }) =>
        h.online ? [] : [{ id: "host", since: h.lastSeen() + offline_min * MINUTE, title: "Host is offline", detail: `Last seen ${time(h.lastSeen())}.`, texts: { title: say("offline"), detail: say("last_seen", { time: time(h.lastSeen()) }) } }],
    host_health: (h, { min_severity }) =>
        hardwareProblems(h).filter((p) => atLeast(p.severity, min_severity)).map((p) => ({ id: p.problem === "raid_degraded" ? "raid" : p.problem, since: p.since + 38 * MINUTE, severity: p.severity, ...problem(p.id, p.title, p.item, p.evidence) })),
    backup_problem: (h) => backupProblems(h).map(({ check, result, since }) => ({ id: check.id, since: since + 11 * MINUTE, ...problem(`backups.${result.problem}`, BACKUP_TITLES[result.problem!], check.name, result.detail!.replace(/\.$/, "")) })),
    file_changed: (h, { min_severity }) =>
        changesOf(h).filter((c) => atLeast(c.severity, min_severity)).map((c) => {
            const code = { added: "file_added", removed: "file_removed", changed: "file_changed", "": "file_changed" }[c.change];
            const title = { added: "New watched file", removed: "Watched file removed", changed: "Watched file changed", "": "Watched file changed" }[c.change];
            const [from, to] = [time(c.after_at_unix!), time(c.seen_at_unix)];
            return {
                id: c.path, since: c.seen_at_unix, severity: c.severity, title: `${title}: ${c.path}`, detail: `It happened between ${from} and ${to}, and not by a package update.`,
                texts: { title: say(code, { path: c.path }), detail: say("file_when", { from, to }) },
            };
        }),
    // Only what is newer than the first scan: the rest is on the page Security.
    finding_new: (h, { min_severity }) =>
        latestFindings(h).filter((f) => f.since && atLeast(f.severity, min_severity)).map((f) => ({
            id: f.id, since: f.since! + 40 * MINUTE, severity: f.severity, title: f.id, detail: "Found by the security scan.", texts: { title: say("problem_of", { finding: f.id, name: f.evidence }), detail: say("found_by_scan") },
        })),
};

export const hitsOf = (h: Host, kind: AlertKind, params: api.Params): Hit[] => FINDERS[kind]?.(h, params) ?? [];
