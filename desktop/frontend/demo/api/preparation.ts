import type * as api from "@/lib/api/schema.gen";
import { HOST_VIEWS, viewPlugins } from "@/pages/host/views";

import type { Host } from "../world/host";
import { hash } from "../world/random";
import { OPENED } from "../world/time";
import { hostsIn } from "../world/world";
import { joined } from "./hosts";
import { HOST, P, type Routes, hostOf } from "./server";

// What the plugins of a host were installed with when its agent came. The
// groups are those of internal/operations/system_plugins.go.
const GROUPS = [
    ["terminal", /-process$/],
    ["files", /-files-(read|write)$/],
    ["system", /-(info|procs|disk|mounts|users|hardware|home-proof|journald|log|history)(-|$)/],
    ["security", /-(security|audit|logins|autostart|credential|net|firewall|file-caps)(-|$)/],
    ["services", /./],
] as const;
type Group = (typeof GROUPS)[number][0];
const ORDER: Group[] = ["terminal", "files", "system", "services", "security"];

const groupOf = (id: string): Group => (/-pkg-audit/.test(id) ? "services" : GROUPS.find(([, like]) => like.test(id))![0]);

async function pluginsOf(h: Host) {
    const all = (await import("./catalog/plugins.json")).default as api.SystemPluginInfo[];
    const needed = new Set(HOST_VIEWS.flatMap((view) => viewPlugins(view, h.os) ?? []));
    return all
        .filter((p) => needed.has(p.id))
        .map((p) => ({ id: p.id, version: p.version, group: groupOf(p.id) }))
        .sort((a, b) => ORDER.indexOf(a.group) - ORDER.indexOf(b.group));
}

/** The round in which the host got its plugins. */
async function first(h: Host): Promise<{ round: api.PreparationRound; plugins: api.PreparedPluginView[] }> {
    const id = `round-${h.id}`;
    const began = joined(h) * 1000 + Math.floor(hash(h.seed, 71) * 1000);
    let at = began + 40;
    const plugins = (await pluginsOf(h)).map((p, i): api.PreparedPluginView => {
        const received_at = at + 5 + Math.floor(hash(h.seed, 72, i) * 12);
        const ended_at = received_at + 25 + Math.floor(hash(h.seed, 73, i) * 70);
        const one = { round: id, plugin_id: p.id, version: p.version, group: p.group, bytes: 90_000 + Math.floor(hash(h.seed, 74, i) * 500_000), attempt: 1, state: "installed" as const, started_at: at, received_at, ended_at };
        at = ended_at;
        return one;
    });
    const total = plugins.length;
    return { round: { id, kind: "first", state: "done", started_at: began, ended_at: at, elapsed_ms: at - began, total, done: total, failed: 0 }, plugins };
}

/** The host that came last gets newer plugins while the visitor looks. */
const newest = (project: string) => hostsIn(project).filter((h) => h.online).sort((a, b) => joined(b) - joined(a))[0];
const EACH = 3000;
const NEWER = 15;

async function upgrade(h: Host): Promise<{ round: api.PreparationRound; plugins: api.PreparedPluginView[] } | undefined> {
    if (h !== newest(h.project.id)) return undefined;
    const id = `upgrade-${h.id}`;
    const began = OPENED * 1000;
    const all = (await pluginsOf(h)).slice(0, NEWER);
    const plugins = all.flatMap((p, i): api.PreparedPluginView[] => {
        const at = began + i * EACH;
        const [received_at, ended_at] = [at + EACH * 0.7, at + EACH];
        const one = { round: id, plugin_id: p.id, version: p.version, group: p.group, bytes: 90_000 + Math.floor(hash(h.seed, 75, i) * 500_000), attempt: 1, started_at: at };
        if (Date.now() < at) return [];
        if (Date.now() < received_at) return [{ ...one, state: "downloading" }];
        return [Date.now() < ended_at ? { ...one, state: "installing", received_at } : { ...one, state: "installed", received_at, ended_at }];
    });
    const [total, done] = [all.length, plugins.filter((p) => p.state === "installed").length];
    const ends = began + total * EACH;
    const over = done === total;
    return { round: { id, kind: "upgrade", state: over ? "done" : "running", started_at: began, ...(over && { ended_at: ends }), elapsed_ms: Math.min(Date.now(), ends) - began, total, done, failed: 0 }, plugins };
}

/** What the row of the host says while it gets plugins. */
export function preparing(h: Host): api.HostPreparing | undefined {
    const done = Math.floor((Date.now() - OPENED * 1000) / EACH);
    return done < NEWER && h === newest(h.project.id) ? { kind: "upgrade", state: "running", total: NEWER, done, failed: 0 } : undefined;
}

async function preparation(h: Host): Promise<api.HostPreparationView> {
    const [before, now] = [await first(h), await upgrade(h)];
    const { round } = now ?? before;
    const running = round.state === "running";
    return {
        state: round.state, percent: (round.done / round.total) * 100, round, rounds: [...(now ? [now.round] : []), before.round], plugins: [...before.plugins, ...(now?.plugins ?? [])],
        ...(running && { current: now!.plugins.at(-1), seconds_left: Math.ceil(((round.total - round.done) * EACH) / 1000) }), milestones: [], failures: [], details: true, next: 1,
    };
}

export const preparationRoutes: Routes = {
    [`GET ${HOST}/preparation`]: (c) => preparation(hostOf(c)),
    [`GET ${P}/preparations`]: async ({ at }): Promise<api.PreparedHosts> => ({
        hosts: await Promise.all(hostsIn(at.project).slice(0, 50).map(async (h) => ({ host_id: h.id, name: h.facts.name, round: (await upgrade(h) ?? await first(h)).round }))),
    }),
};
