import type * as api from "@/lib/api/schema.gen";

import { NIGHTLY } from "../world/backup";
import { changed } from "../world/changes";
import type { File } from "../world/files";
import type { Host } from "../world/host";
import { ADA } from "../world/people";
import { DAY, GB, HOUR, KB, OPENED, iso, now } from "../world/time";
import { fleet } from "../world/world";
import { USER } from "./about";
import { collectedAt } from "./audits";
import { textsOf } from "./findings";
import { hasTag } from "./host_tags";
import { page } from "./pages";
import { HOST, P, type Routes, hostOf, notFound } from "./server";

type Check = api.BackupCheck;

const checks: Check[] = [
    { id: "nightly-share", name: "Nightly copy of the share", path: `${NIGHTLY}/share-*.tar.gz`, tag: "role=files", max_age_sec: DAY, min_size: GB, updated_at_unix: OPENED - 171 * DAY - 4211, updated_by: ADA.id },
    { id: "shop-dump", name: "Dump of the shop database", path: "/var/lib/postgresql/backup/shop-*.dump", tag: "role=db", max_age_sec: 26 * HOUR, min_size: GB, updated_at_unix: OPENED - 171 * DAY - 3907, updated_by: ADA.id },
];

const hostsOf = (tag?: string) => fleet.filter((h) => !tag || hasTag(h, tag));

/** The files that a pattern with * means, the newest first. */
function matching(h: Host, pattern: string): { path: string; file: File }[] {
    const dir = pattern.slice(0, pattern.lastIndexOf("/")) || "/";
    const name = new RegExp(`^${pattern.replace(/[.+?^${}()|[\]\\]/g, "\\$&").replaceAll("*", "[^/]*")}$`);
    const all = h.files.find(dir)?.kind === "dir" ? [...h.files.walk(dir)] : [];
    return all.flatMap(([path, node]) => (node.kind === "file" && name.test(path) ? [{ path, file: node }] : [])).sort((a, b) => b.file.mtime - a.file.mtime);
}

const minute = (unix: number) => `${iso(unix).slice(0, 16).replace("T", " ")} UTC`;
const hours = (sec: number) => (sec % DAY !== 0 || sec < 2 * DAY ? `${Math.floor(sec / HOUR)} hours` : `${sec / DAY} days`);
const size = (bytes: number) => (bytes >= GB ? `${(bytes / GB).toPrecision(4)} GiB` : `${(bytes / KB ** 2).toPrecision(4)} MiB`);

type Judged = Pick<api.Backup, "state"> & Partial<api.Backup>;

/** As the server judges files: is one there, is it new enough, and is it as large as it should be. */
function judge(check: Check, files: { path: string; file: File }[], at: number): Judged {
    const [newest, ...before] = files;
    const problem = (kind: NonNullable<api.Backup["problem"]>, detail: string): Judged => ({ state: "problem", problem: kind, detail });
    if (!newest) return check.tag ? problem("backup_missing", `No file matches ${check.path}.`) : { state: "absent" };
    const { path, file } = newest;
    if (at - file.mtime > check.max_age_sec) return problem("backup_old", `${path} was at ${minute(file.mtime)}, more than ${hours(check.max_age_sec)} ago.`);
    if (check.age_only) return { state: "good" };
    if (file.size < (check.min_size ?? 1)) return problem("backup_empty", `${path} of ${minute(file.mtime)} has ${size(file.size)}, less than ${size(check.min_size ?? 1)}.`);
    const usual = before.slice(0, 5).map((f) => f.file.size).sort((a, b) => a - b)[Math.floor(Math.min(5, before.length) / 2)];
    if (before.length < 3 || !usual) return { state: "good" };
    return { ...(file.size < usual / 2 ? problem("backup_small", `${path} of ${minute(file.mtime)} has ${size(file.size)}, the ${Math.min(5, before.length)} before it about ${size(usual)}.`) : { state: "good" }), usual_size: usual };
}

function look(h: Host, check: Check): api.Backup {
    const target = check.path ?? check.unit ?? "";
    const base = { target, since_unix: Math.max(check.updated_at_unix, h.facts.installedAt) };
    const at = h.online ? now() : h.lastSeen();
    if (check.unit) {
        const service = h.service(check.unit.replace(/\.timer$/, ".service"));
        if (!service) return { ...base, state: check.tag ? "problem" : "absent", ...(check.tag && { problem: "backup_missing", detail: `systemd does not know the unit ${target}.` }) };
        const failed = service.state === "failed";
        return { ...base, found: true, newest_unix: failed ? service.since - DAY : service.since, state: failed && at - service.since + DAY > check.max_age_sec ? "problem" : "good", ...(failed && { problem: "backup_old", detail: `${target} was at ${minute(service.since - DAY)}, more than ${hours(check.max_age_sec)} ago.` }) };
    }
    const files = matching(h, target);
    return { ...base, found: files.length > 0, matched: files.length, newest_unix: files[0]?.file.mtime, files: files.slice(0, 6).map(({ path, file }) => ({ path, size: file.size, mtime_unix: file.mtime })), ...judge(check, files, at) };
}

async function resultOf(h: Host, check: Check): Promise<api.Backup> {
    const result = look(h, check);
    return result.problem ? { ...result, ...(await textsOf(`backups.${result.problem}`)) } : result;
}

export interface BackupProblem {
    check: Check;
    result: api.Backup;
    since: number;
}
export const backupProblems = (h: Host): BackupProblem[] =>
    checks.filter((c) => hostsOf(c.tag).includes(h)).map((check) => ({ check, result: look(h, check) })).filter(({ result }) => result.state === "problem")
        .map((p) => ({ ...p, since: p.result.problem === "backup_old" ? Math.min(now(), p.result.newest_unix! + p.check.max_age_sec) : now() }));

async function ofHost(h: Host): Promise<api.HostBackups> {
    const mine = checks.filter((c) => hostsOf(c.tag).includes(h));
    const backups = await Promise.all(mine.map(async (check): Promise<api.HostBackup> => {
        const result = await resultOf(h, check);
        return { check, result, state: result.state };
    }));
    return { host_id: h.id, collected: true, collected_at_unix: collectedAt(h), incomplete: false, policy_mode: "full", backups };
}

const view = (check: Check): api.BackupCheckView => {
    const states = hostsOf(check.tag).map((h) => look(h, check).state);
    return { ...check, hosts: states.length, states: Object.fromEntries([...Map.groupBy(states, (s) => s)].map(([s, all]) => [s, all.length])) };
};

function checkOf(id = ""): Check {
    const check = checks.find((c) => c.id === id);
    if (!check) throw notFound("backup check");
    return check;
}
const saved = (fields: api.SaveBackupCheckRequest) => ({ ...fields, updated_at_unix: now(), updated_by: USER.id });

export const backupRoutes: Routes = {
    [`GET ${HOST}/backups`]: (c) => ofHost(hostOf(c)),
    [`POST ${HOST}/backups/refresh`]: (c) => ofHost(hostOf(c)),
    [`GET ${HOST}/backups/:check`]: (c): api.BackupFiles => {
        const check = checkOf(c.at.check);
        const { items, next_cursor } = page(matching(hostOf(c), check.path ?? "").map(({ path, file }) => ({ path, size: file.size, made_at_unix: file.mtime })), c.query);
        return { check, files: items, next_cursor };
    },
    [`GET ${P}/inventory/backup-checks`]: (): api.BackupChecks => ({ checks: checks.map(view), max_checks: 50, can_edit: true }),
    [`POST ${P}/inventory/backup-checks`]: async (c) => {
        const check = { id: `check-${now()}`, ...saved(await c.json<api.SaveBackupCheckRequest>()) };
        checks.push(check);
        changed();
        return check;
    },
    [`PUT ${P}/inventory/backup-checks/:check`]: async (c) => {
        const old = checkOf(c.at.check);
        const check = { id: old.id, ...saved(await c.json<api.SaveBackupCheckRequest>()) };
        checks.splice(checks.indexOf(old), 1, check);
        changed();
        return check;
    },
    [`DELETE ${P}/inventory/backup-checks/:check`]: ({ at }) => {
        checks.splice(checks.indexOf(checkOf(at.check)), 1);
        changed();
        return { deleted: true };
    },
    [`GET ${P}/inventory/backup-checks/:check/hosts`]: async ({ at, query }): Promise<api.BackupCheckHosts> => {
        const check = checkOf(at.check);
        const { items, next_cursor } = page(hostsOf(check.tag), query);
        return {
            next_cursor,
            hosts: await Promise.all(items.map(async (h) => {
                const result = await resultOf(h, check);
                return { host_id: h.id, hostname: h.facts.name, checked_at_unix: collectedAt(h), result, state: result.state };
            })),
        };
    },
    [`GET ${P}/inventory/backup-check-preview`]: ({ query }): api.BackupCheckPreview => {
        const hosts = hostsOf(query.get("tag") ?? undefined);
        return { hosts_total: hosts.length, hosts: hosts.slice(0, 20).map((h) => ({ host_id: h.id, hostname: h.facts.name })) };
    },
};
