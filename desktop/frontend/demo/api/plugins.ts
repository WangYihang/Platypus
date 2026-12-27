import type * as api from "@/lib/api/schema.gen";
import { HOST_VIEWS, viewPlugins } from "@/pages/host/views";

import { networkOf } from "../world/address";
import { KERNEL } from "../world/base";
import type { Host, LogLine } from "../world/host";
import { hash } from "../world/random";
import { DAY, OPENED, now } from "../world/time";
import { hostByID } from "../world/world";
import { act } from "./at_work";
import { listeners } from "./listeners";
import { caps, cronJobs, firewall, installedPackages, upgradable, users } from "./plugin_lists";
import { databases, webServers } from "./plugin_reports";
import { AGENT, P, type Routes, hostOf } from "./server";

const id = (name: string) => `com.platypus.sys-${name}`;
/** All that the views of a host may need: then none of them asks to install one. */
const idsOf = ({ os, role }: Host) => new Set([...HOST_VIEWS.flatMap((view) => viewPlugins(view, os) ?? []), ...(role.plugins ?? []).map(id)]);

/** 90 KB, so only the pages that list them load it. */
const included = async () => (await import("./catalog/plugins.json")).default as api.SystemPluginInfo[];

const installed = async (h: Host, ids = idsOf(h)): Promise<api.InstalledPlugin[]> =>
    (await included()).filter((p) => ids.has(p.id)).map((p) => ({
        id: p.id, name: p.name, version: p.version, author: "Platypus", enabled: true, granted_capabilities: p.capabilities, install_unix: OPENED - 27 * DAY - 8123, publisher_key_id: "", publisher_status: "system",
    }));

export type Method = (h: Host, asked: Record<string, unknown>) => object;

const filesystems: Method = (h) => ({
    filesystems: h.files.disks.map((d) => {
        const used = h.files.used(d);
        return { source: d.device, fstype: d.fstype, mountpoint: d.mountpoint, sizeBytes: d.total, usedBytes: used, availableBytes: d.total - used, percentUsed: Math.ceil((used / d.total) * 100) };
    }),
});

const mounts: Method = (h) => {
    const all = h.files.disks.map((d) => ({ source: d.device, mountpoint: d.mountpoint, fstype: d.fstype, options: "rw,relatime" }));
    return { mounts: all, fstab: all.map((m) => ({ ...m, options: "defaults", mounted: true })) };
};

const units: Method = (h) => ({
    units: h.services.map((s) => ({ name: s.name, load: "loaded", active: s.state, sub: { active: "running", inactive: "dead", failed: "failed" }[s.state], description: s.description })),
    totalCount: h.services.length,
});

export function unitAction(h: Host, name: string, action: string): string | undefined {
    const service = h.service(name);
    if (!service) return `Unit ${name} not found.`;
    if (name.startsWith(h.kind.agent) && action !== "enable") return "The demo needs its agent.";
    if (action === "stop" || action === "restart") h.stop(service);
    const works = action === "start" || action === "restart" ? h.start(service) : true;
    return works ? undefined : `Job for ${service.name} failed because the control process exited with error code.`;
}

const unitAct: Method = (h, { name, action }) => {
    const error = unitAction(h, String(name), String(action));
    return error ? { error } : {};
};

const entry = (l: LogLine, i: number) => ({ timestampUs: l.at * 1e6, ...(l.unit === KERNEL ? { identifier: KERNEL } : { unit: l.unit }), message: l.message, priority: l.priority, cursor: String(i) });

const text = (value: unknown) => (typeof value === "string" ? value : "");

const query: Method = (h, { priority, lines = 200, kernel, ...asked }) => {
    const [unit, grep] = [text(asked.unit), text(asked.grep)];
    const wanted = (l: LogLine) =>
        (!kernel || l.unit === KERNEL) && (!unit || l.unit === unit || l.unit === `${unit}.service`) && (!priority || l.priority <= Number(priority)) && l.message.includes(grep);
    return { entries: h.journal.map(entry).filter((_, i) => wanted(h.journal[i]!)).slice(-Number(lines)) };
};

/** Ports that only administrators and other machines use: nobody is there for long. */
const FOR_ADMINS = new Set([22, 135, 3389, 5900, 5985]);

/** Who is connected to the ports of a host: each stays for a minute or two. */
export function connections(h: Host) {
    const turn = (i: number) => Math.floor((now() + i * 31) / 97);
    // Those of an office host sit in the same network.
    const [network, first, many] = h.role.hours ? [networkOf(h.facts.ip), 70, 25] : ["203.0.113", 20, 200];
    const peer = (n: number) => `${network}.${first + Math.floor(n * many)}`;
    return listeners(h).filter((l) => l.exposure === "any" && !FOR_ADMINS.has(l.port)).flatMap((l) =>
        Array.from({ length: 2 + Math.floor(hash(h.seed, l.port, turn(0)) * 5) }, (_, i) => ({
            proto: l.protocol, localAddr: h.facts.ip, localPort: l.port, peerAddr: peer(hash(h.seed, l.port, i, turn(i))), peerPort: 40_000 + Math.floor(hash(i, l.port, h.seed, turn(i)) * 20_000),
            state: "ESTABLISHED", pid: l.owners[0]!.pid, process: l.owners[0]!.name,
        })),
    );
}

/** Whether a filter of a page is in what it is about. */
export const found = (about: string, filter: unknown) => typeof filter !== "string" || about.toLowerCase().includes(filter.toLowerCase());

const METHODS: Record<string, Method> = {
    [`${id("disk-linux")} list_filesystems`]: filesystems,
    [`${id("mounts-linux")} list_mounts`]: mounts,
    [`${id("systemd-linux")} list_units`]: units,
    [`${id("systemd-linux")} unit_action`]: unitAct,
    [`${id("journald-linux")} query`]: query,
    [`${id("net-linux")} list_connections`]: (h) => ({ connections: connections(h) }),
    [`${id("pkg-linux")} list_installed`]: installedPackages,
    [`${id("pkg-linux")} list_upgradable`]: upgradable,
    [`${id("users-linux")} list_users`]: users,
    [`${id("cron-linux")} list_cron_jobs`]: cronJobs,
    [`${id("firewall-linux")} list_firewall_rules`]: firewall,
    [`${id("file-caps-linux")} list_file_caps`]: caps,
    [`${id("databases-linux")} report`]: databases,
    [`${id("web-servers-linux")} report`]: webServers,
    [`${id("process")} kill`]: (h, { pid }) => (h.kill(Number(pid)) ? {} : { error: "Operation not permitted" }),
};

/** Those of Windows and macOS are loaded when somebody opens such a host. */
const methods = async (): Promise<Record<string, Method>> => {
    const { WINDOWS, DARWIN } = await import("./plugin_answers");
    return { ...METHODS, ...Object.fromEntries(Object.entries({ ...WINDOWS, ...DARWIN }).map(([name, method]) => [id(name), method])) };
};

const encode = (answer: object) => btoa(String.fromCharCode(...new TextEncoder().encode(JSON.stringify(answer))));
const decode = (payload: string): Record<string, unknown> => (payload ? JSON.parse(new TextDecoder().decode(Uint8Array.from(atob(payload), (c) => c.charCodeAt(0)))) : {});

async function call(agent: string, body: api.BulkPluginCallRequest): Promise<api.BulkPluginCallResult> {
    const host = hostByID(agent);
    const name = `${body.plugin_id} ${body.method}`;
    const method = METHODS[name] ?? (await methods())[name];
    if (!host?.online) return { agent_id: agent, ok: false, error: "agent is offline" };
    if (!method) return { agent_id: agent, ok: false, error: `${body.plugin_id} ${body.method}: not part of the demo` };
    const asked = decode(body.payload ?? "");
    const answer = () => method(host, asked);
    if (body.method !== "unit_action") return { agent_id: agent, ok: true, payload: encode(answer()) };
    const [target, action] = [String(asked.name), String(asked.action) as api.Acting["action"]];
    return { agent_id: agent, ok: true, payload: encode(await act(host, { kind: "service", target, action }, target, answer)) };
}

export const pluginRoutes: Routes = {
    [`GET ${AGENT}/plugins`]: async (c) => ({ plugins: await installed(hostOf(c)) }),
    [`GET ${AGENT}/plugin_compat`]: (): api.PluginCompatJSON => ({ agent_support: { features: [], host_functions: [], legacy: false }, blocks: [] }),
    [`GET ${AGENT}/plugin_reports`]: async (c): Promise<api.PluginReports> => {
        const h = hostOf(c);
        return { plugins: h.role.plugins ? (await installed(h, new Set(h.role.plugins.map(id)))).map((p) => ({ id: p.id, name: p.name })) : [] };
    },
    [`GET ${P}/plugins/updates`]: () => ({ updates: [] }),
    "GET /api/v1/system-plugins": async (): Promise<api.SystemPluginsResponse> => ({ plugins: await included() }),
    [`POST ${P}/agents/bulk/plugin_call`]: async (c) => {
        const body = await c.json<api.BulkPluginCallRequest>();
        return { results: await Promise.all((body.agent_ids ?? []).map((a) => call(a, body))) } satisfies api.BulkPluginCallResponse;
    },
};
