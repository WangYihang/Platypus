import type * as api from "@/lib/api/schema.gen";
import { HOST_VIEWS, viewPlugins } from "@/pages/host/views";

import type { Host } from "../world/host";
import { hash } from "../world/random";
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

async function preparation(h: Host): Promise<api.HostPreparationView> {
    const { round, plugins } = await first(h);
    return { state: "done", percent: 100, round, rounds: [round], plugins, milestones: [], failures: [], details: true, next: 1 };
}

export const preparationRoutes: Routes = {
    [`GET ${HOST}/preparation`]: (c) => preparation(hostOf(c)),
    [`GET ${P}/preparations`]: async ({ at }): Promise<api.PreparedHosts> => ({
        hosts: await Promise.all(hostsIn(at.project).slice(0, 50).map(async (h) => ({ host_id: h.id, name: h.facts.name, round: (await first(h)).round }))),
    }),
};
