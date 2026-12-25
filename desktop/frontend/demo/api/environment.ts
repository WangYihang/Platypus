import type * as api from "@/lib/api/schema.gen";
import type { HostEnvFile, HostEnvProcess, HostEnvSnapshot } from "@/lib/api/hosts";

import { world } from "../world/current";
import { logins, uidOf } from "../world/accounts";
import { textOf } from "../world/files";
import type { Container, Host, Process } from "../world/host";
import { hex } from "../world/random";
import { collected, collectedAt } from "./audits";
import { elsewhere } from "./environment_elsewhere";
import { csvOf } from "./csv";
import { chosenHosts, lets, page } from "./pages";
import { type Call, HOST, P, type Routes, hostOf } from "./server";

type Variables = Record<string, string>;

const PATH = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin";
const pairs = (text: string, pattern: RegExp): Variables => Object.fromEntries([...text.matchAll(pattern)].map(([, name = "", value = ""]) => [name, value.replace(/^"|"$/g, "")]));

const read = (h: Host, path: string) => {
    const file = h.files.find(path);
    return file?.kind === "file" ? textOf(file) : "";
};

/** A container has what its compose file gives it, itself or in a file. */
function ofContainer(h: Host, c: Container): Variables {
    const service = read(h, `${c.folder}/compose.yaml`).split(/^ {2}(?=\w)/m).find((s) => s.startsWith(`${c.name}:`) || s.includes(`container_name: ${c.name}\n`)) ?? "";
    const own = { ...pairs(read(h, `${c.folder}/.env`), /^(\w+)=(.*)$/gm), ...pairs(service, /^ {6}([A-Z]\w+): (.*)$/gm) };
    return { HOME: "/home/node", HOSTNAME: h.containerID(c).slice(0, 12), PATH, ...own };
}

function ofProcess(h: Host, p: Process): Variables {
    const container = h.containers.find((c) => c.pid === p.pid);
    if (container) return ofContainer(h, container);
    if (p.pid === 1) return { HOME: "/", TERM: "linux" };
    const lang = !h.rpm ? "C.UTF-8" : world.language === "zh" ? "zh_CN.UTF-8" : "en_US.UTF-8";
    const base = { INVOCATION_ID: hex(`${h.id} ${p.pid} ${p.started}`, 32), JOURNAL_STREAM: `8:${20_000 + p.pid * 7}`, LANG: lang, PATH };
    return p.user === "root" ? base : { ...base, HOME: h.files.find(`/var/lib/${p.user}`) ? `/var/lib/${p.user}` : h.files.find(`/home/${p.user}`) ? `/home/${p.user}` : "/", LOGNAME: p.user, USER: p.user };
}

const processesOf = (h: Host): HostEnvProcess[] =>
    !h.linux ? elsewhere(h).processes :
    h.processes().filter((p) => p.started <= collectedAt(h) || h.online).map((p) => ({ pid: p.pid, ppid: p.ppid, uid: uidOf(p.user), user: p.user, name: p.name, cmdline: p.command.split(" "), executable: p.command.startsWith("/") ? p.command.split(" ")[0] : undefined, cwd: "/", started_at_unix: p.started, environment: ofProcess(h, p) }));

const files = (): [path: string, user: string][] => [["/etc/environment", "root"], ["/etc/default/locale", "root"], ["/root/.bashrc", "root"], ...logins().map((user): [string, string] => [`/home/${user}/.bashrc`, user])];

const filesOf = (h: Host): HostEnvFile[] =>
    !h.linux ? elsewhere(h).files :
    files().filter(([path]) => h.files.find(path)).map(([path, user]) => ({ path, user, kind: path.startsWith("/etc") ? "system" : "user", variables: pairs(read(h, path), /^\s*(?:export )?(\w+)=(.*)$/gm) }));

function snapshot(h: Host): HostEnvSnapshot {
    const [processes, files] = [processesOf(h), filesOf(h)];
    const count = [...processes.map((p) => p.environment!), ...files.map((f) => f.variables!)].reduce((sum, v) => sum + Object.keys(v).length, 0);
    return { collected_at_unix: collectedAt(h), hostname: h.facts.name, agent_pid: h.agentPid, processes, files, process_count: processes.length, file_count: files.length, variable_count: count };
}

const view = (h: Host): api.HostEnvironmentResult => ({ host_id: h.id, project_id: h.project.id, policy_mode: "full", redaction: "none", collected_at_unix: collectedAt(h), updated_at_unix: collectedAt(h) + 1, snapshot: { ...snapshot(h) } });

/** Each variable of a host with where it is from, also for the comparison. */
export function variablesOf(h: Host): api.EnvMatch[] {
    const from = { host_id: h.id, hostname: h.facts.name, collected_at_unix: collectedAt(h) };
    return [
        ...processesOf(h).flatMap((p) => Object.entries(p.environment!).map(([name, value]) => ({ ...from, name, value, source: "process" as const, process: p.name, pid: p.pid, user: p.user }))),
        ...filesOf(h).flatMap((f) => Object.entries(f.variables!).map(([name, value]) => ({ ...from, name, value, source: "file" as const, path: f.path, user: f.user }))),
    ];
}

function found(c: Call): api.EnvMatch[] {
    const { query } = c;
    const [name, value] = [(query.get("name") ?? "").toLowerCase(), (query.get("value") ?? "").toLowerCase()];
    const fits = (text: string, asked: string) => !asked || (query.get("exact") === "true" ? text.toLowerCase() === asked : text.toLowerCase().includes(asked));
    return chosenHosts(c).flatMap(variablesOf).filter((m) => fits(m.name, name) && fits(m.value, value) && lets(query, "source", m.source));
}

function search(c: Call): api.EnvSearchResult {
    const { items, next_cursor } = page(found(c), c.query);
    return { matches: items, next_cursor, hosts_scanned: chosenHosts(c).length, limit: Number(c.query.get("limit")) || 50, redaction: "none", truncated: false };
}

export const environmentRoutes: Routes = {
    [`GET ${HOST}/env`]: (c) => view(hostOf(c)),
    [`POST ${HOST}/env/refresh`]: (c) => ({ ...collected(hostOf(c)), ...view(hostOf(c)) }),
    [`GET ${P}/inventory/env/search`]: search,
    [`GET ${P}/inventory/env/export`]: (c) => csvOf(found(c), ["hostname", "source", "process", "path", "user", "name", "value"], c.query),
};
