import type * as api from "@/lib/api/schema.gen";

import { uidOf } from "../world/accounts";
import { type File, textOf } from "../world/files";
import type { Host } from "../world/host";
import { hex } from "../world/random";
import { now } from "../world/time";
import { type Change, DEFAULTS, Watched } from "../world/watched";
import { fleet, linuxIn, projectOf } from "../world/world";
import { USER } from "./about";
import { collected, readAgain } from "./audits";
import { countSeverities } from "./findings";
import { has, lets, page } from "./pages";
import { type Call, HOST, P, type Routes, hostOf, notFound } from "./server";

const watched = new Map(fleet.filter((h) => h.linux).map((h) => [h.id, new Watched(h)]));
/** Changes that somebody agreed to, for the history of a file. */
const accepted: api.FileVersionView[] = [];

const closed = (file: File) => (file.mode & 0o004) === 0;

function state(file: File | undefined): api.FileState {
    if (!file) return { type: "missing" };
    const uid = uidOf(file.owner);
    return { type: "file", size: file.size, mode: file.mode, uid, gid: uid, mtime_unix: file.mtime, ...(closed(file) ? { private: "path" } : { sha256: hex(textOf(file), 64) }) };
}

const idOf = (h: Host, c: Change) => `${h.facts.name}-${hex(`${c.path} ${c.seen}`, 12)}`;

const view = (h: Host, c: Change): api.FileVersionView => ({
    id: idOf(h, c), host_id: h.id, path: c.path, severity: c.severity, change: !c.before ? "added" : !c.after ? "removed" : "changed", review: "open", seen_at_unix: c.seen, after_at_unix: c.from,
    state: state(c.after), accepted: state(c.before),
});

export const changesOf = (h: Host): api.FileVersionView[] => watched.get(h.id)?.changes().map((c) => view(h, c)) ?? [];

function summary(h: Host): api.HostFileIntegrity {
    const open = changesOf(h);
    const mine = watched.get(h.id)!;
    return { ...collected(h), policy_mode: "full", files: mine.now().length, baseline_at_unix: mine.since, not_reviewed: 0, open: countSeverities(open), unread: [], warnings: [] };
}

function files(h: Host, query: URLSearchParams) {
    const changes = new Map(changesOf(h).map((c) => [c.path, c]));
    const since = watched.get(h.id)!.since;
    const all = watched.get(h.id)!.now().map(({ path, file, severity }): api.FileVersionView =>
        changes.get(path) ?? { id: `${h.facts.name}-${hex(path, 12)}`, host_id: h.id, path, severity, change: "", review: "baseline", seen_at_unix: since, state: state(file) });
    const { items, next_cursor } = page(all.filter((f) => has(query, f.path)).sort((a, b) => (a.path < b.path ? -1 : 1)), query, 200);
    return { files: items, next_cursor };
}

type Row = api.Line;

/** The lines of both, with what they share found once: the files here are short. */
function diff(before: string, after: string): Row[] {
    const [a, b] = [before, after].map((t) => t.split("\n").slice(0, t.endsWith("\n") ? -1 : undefined)) as [string[], string[]];
    const common = Array.from({ length: a.length + 1 }, () => Array.from(b, () => 0).concat(0));
    for (let i = a.length - 1; i >= 0; i--) for (let j = b.length - 1; j >= 0; j--) common[i]![j] = a[i] === b[j] ? common[i + 1]![j + 1]! + 1 : Math.max(common[i + 1]![j]!, common[i]![j + 1]!);
    const rows: Row[] = [];
    for (let i = 0, j = 0; i < a.length || j < b.length; ) {
        if (i < a.length && j < b.length && a[i] === b[j]) rows.push({ op: " ", text: a[i]!, old: ++i, new: ++j });
        else if (i < a.length && (j >= b.length || common[i + 1]![j]! >= common[i]![j + 1]!)) rows.push({ op: "-", text: a[i]!, old: ++i });
        else rows.push({ op: "+", text: b[j]!, new: ++j });
    }
    const near = (i: number) => rows.slice(Math.max(0, i - 3), i + 4).some((r) => r.op !== " ");
    return rows.filter((_, i) => near(i));
}

function diffOf(h: Host, id: string): api.FileDiff {
    const change = watched.get(h.id)!.changes().find((c) => idOf(h, c) === id);
    if (!change) return { id, path: accepted.find((v) => v.id === id)?.path ?? "", lines: [], reason: "not_kept" };
    const { path, before, after } = change;
    if ([before, after].some((f) => f && closed(f))) return { id, path, lines: [], reason: "private" };
    const lines = diff(before ? textOf(before) : "", after ? textOf(after) : "");
    return { id, path, lines, ...(lines.every((l) => l.op === " ") && { lines: [], reason: "same_content" as const }) };
}

function accept(h: Host, changes: api.FileVersionView[], note?: string): number {
    for (const c of changes) {
        accepted.unshift({ ...c, review: "accepted", reviewed_by: USER.username, reviewed_at_unix: now(), note });
        watched.get(h.id)!.accept(c.path);
    }
    return changes.length;
}

const hashOfState = (v: api.FileVersionView) => hex(`${v.state.sha256} ${v.state.mode} ${v.state.type}`, 16);

function groups({ at, query }: Call): { groups: api.FileGroup[]; total: number } {
    const open = linuxIn(at.project).flatMap((h) => changesOf(h).map((v) => ({ h, v }))).filter(({ v }) => has(query, v.path));
    const all = [...Map.groupBy(open, ({ v }) => `${v.path} ${hashOfState(v)}`).values()].map((same): api.FileGroup => {
        const { v } = same[0]!;
        const seen = same.map((s) => s.v.seen_at_unix);
        return {
            path: v.path, state: v.state, state_hash: hashOfState(v), severity: v.severity, hosts_total: same.length, hosts: same.map(({ h }) => ({ host_id: h.id, hostname: h.facts.name })),
            first_seen_unix: Math.min(...seen), last_seen_unix: Math.max(...seen),
        };
    });
    return { groups: all, total: all.length };
}

const BASE = `${HOST}/file-integrity`;
const watch = ({ at }: Call): api.FileWatchView => ({ defaults: DEFAULTS, entries: projectOf(at.project).watched, disabled: [], max_entries: 50, updated_at_unix: watched.get(linuxIn(at.project)[0]!.id)!.since, updated_by: USER.username });

export const fileIntegrityRoutes: Routes = {
    [`GET ${BASE}`]: (c) => summary(hostOf(c)),
    [`POST ${BASE}/refresh`]: readAgain,
    [`GET ${BASE}/files`]: (c) => files(hostOf(c), c.query),
    [`GET ${BASE}/changes`]: (c): api.FileChanges => {
        const h = hostOf(c);
        const all = [...changesOf(h), ...accepted.filter((v) => v.host_id === h.id)].filter((v) => lets(c.query, "review", v.review) && lets(c.query, "path", v.path));
        const { items, next_cursor } = page(all, c.query);
        return { ...collected(h), changes: items, next_cursor };
    },
    [`GET ${BASE}/changes/:change/diff`]: (c) => diffOf(hostOf(c), c.at.change!),
    [`POST ${BASE}/accept`]: async (c) => {
        const { ids = [], note } = await c.json<{ ids?: string[]; note?: string }>();
        return { accepted: accept(hostOf(c), changesOf(hostOf(c)).filter((v) => ids.includes(v.id)), note) };
    },
    [`GET ${P}/inventory/file-changes`]: groups,
    [`GET ${P}/inventory/stopped`]: () => ({ hosts: [] }),
    [`POST ${P}/inventory/file-changes/accept`]: async (c) => {
        const { path, state_hash, note } = await c.json<{ path: string; state_hash: string; note?: string }>();
        const done = linuxIn(c.at.project).reduce((sum, h) => sum + accept(h, changesOf(h).filter((v) => v.path === path && hashOfState(v) === state_hash), note), 0);
        if (done === 0) throw notFound("change");
        return { accepted: done };
    },
    [`GET ${P}/inventory/file-watch`]: watch,
};
