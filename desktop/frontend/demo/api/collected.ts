import type * as api from "@/lib/api/schema.gen";

import type { Container, Host, Port, Service } from "../world/host";
import { hex } from "../world/random";
import { GB, HOUR, iso } from "../world/time";
import { PROJECT } from "../world/world";
import { collectedAt } from "./hosts";
import { HOST, type Routes, hostOf, liveHost } from "./server";

export const SERVICE_FAILED = {
    title: "Service failed",
    description: "The service or timed job ended with an error and does not run. A timed job stays failed until its next good run.",
    remediation: "Read its last log lines with `journalctl -u NAME`, remove the cause and start it again. `systemctl reset-failed NAME` clears the state of one that is no longer needed.",
};

export const failedServices = (h: Host) => h.services.filter((s) => s.state === "failed");
const collected = (h: Host) => ({ host_id: h.id, collected: true, collected_at_unix: collectedAt(h), incomplete: false });

function audit(h: Host): api.HostAudit {
    const failed = failedServices(h).length;
    return {
        ...collected(h), project_id: PROJECT, policy_mode: "masked", items_total: h.services.length, types: { service: h.services.length }, users: [], warnings: [], counts: failed ? { high: 1 } : {},
        findings: failed ? [{ check_id: "services.service_failed", severity: "high", confidence: "high", evidence: "", ...SERVICE_FAILED }] : [],
    };
}

const service = (s: Service): api.Service => ({
    type: "service", name: s.name, load: "loaded", active: s.state, sub: { active: "running", inactive: "dead", failed: "failed" }[s.state], changed_at_unix: s.since, exit_code: s.exitCode,
    ...(s.state === "failed" && { result: "exit-code", last_good_unix: s.since - 24 * HOUR, flags: [{ flag: "service_failed", severity: "high" as const }] }),
});

function services(h: Host, query: URLSearchParams) {
    const items = h.services.map(service).filter((s) => !query.has("flagged") || s.flags);
    return { ...collected(h), items, total: items.length };
}

export const imageID = (image: string) => hex(image, 64);

function container(h: Host, c: Container, seq: number): api.Container {
    return {
        seq, id: h.containerID(c), name: c.name, image: c.image, image_id: `sha256:${imageID(c.image)}`, state: c.state, command: c.program.command, runtime: "docker", user: c.program.user,
        created: iso(c.created), started: iso(c.state === "running" ? c.since : c.created), finished: c.state === "running" ? "" : iso(c.since), restart: "unless-stopped", networks: ["shop"],
        ports: c.port ? [{ container_port: c.port.container, host_port: c.port.host, host_ip: "127.0.0.1", protocol: "tcp" }] : [],
        cap_add: [], cap_drop: [], devices: [], flags: [], host_namespaces: [], labels: [], mounts: [], privileged: false, read_only_rootfs: false, security: [],
    };
}

function containers(h: Host): api.HostContainers {
    const states = Map.groupBy(h.containers, (c) => c.state);
    return {
        ...collected(h), project_id: PROJECT, policy_mode: "masked", findings: [], warnings: [], containers_total: h.containers.length, images_total: images(h).length,
        states: Object.fromEntries([...states].map(([state, all]) => [state, all.length])),
        runtimes: [h.containers.length > 0 ? { runtime: "docker", status: "ok", version: "28.1.1" } : { runtime: "docker", status: "missing" }],
    };
}

function containerList(h: Host, query: URLSearchParams): api.HostContainerList {
    const q = (query.get("q") ?? "").toLowerCase();
    const state = query.get("state");
    const all = h.containers.map((c, i) => container(h, c, i)).filter((c) => (!state || c.state === state) && !query.has("flagged") && `${c.name} ${c.image}`.toLowerCase().includes(q));
    return { ...collected(h), containers: all, total: all.length, commands_searched: true, redaction: "policy" };
}

const images = (h: Host): api.ContainerImage[] =>
    [...Map.groupBy(h.containers, (c) => c.image)].map(([image, used], seq) => ({
        seq, id: `sha256:${imageID(image)}`, runtime: "docker", tags: [image], digests: [], containers: used.length, created: iso(used[0]!.created - 3 * HOUR), size: 0.4 * GB,
    }));

function listener(port: Port, owner: api.ListenerOwner): api.InventoryListener {
    const address = port.local ? "127.0.0.1" : "0.0.0.0";
    return { protocol: port.protocol ?? "tcp", family: "ipv4", address, port: port.port, exposure: port.local ? "loopback" : "any", user: owner.user, processes: 1, owners: [owner] };
}

/** The ports that somebody waits on, with the process: also for ss. */
export function listeners(h: Host): api.InventoryListener[] {
    const running = h.processes();
    const owner = (pid?: number): api.ListenerOwner => {
        const p = running.find((r) => r.pid === pid)!;
        return { pid: p.pid, ppid: p.ppid, name: p.name, user: p.user, command: p.command, exe: p.command.split(" ")[0] };
    };
    const ofServices = h.services.filter((s) => s.pid).flatMap((s) => (s.ports ?? []).map((p) => listener(p, { ...owner(s.pid), unit: s.name })));
    const ofContainers = h.containers.flatMap((c) =>
        c.pid && c.port ? [listener({ port: c.port.host, local: true }, { ...owner(c.pid), container_id: h.containerID(c), container_name: c.name })] : [],
    );
    return [...ofServices, ...ofContainers].sort((a, b) => a.port - b.port);
}

function hostListeners(h: Host): api.HostListeners {
    const all = listeners(h);
    return { host_id: h.id, listeners: all, total: all.length, owners_supported: true, unreadable_processes: 0, redaction: "policy" };
}

export const collectedRoutes: Routes = {
    [`GET ${HOST}/services`]: (c) => audit(hostOf(c)),
    [`GET ${HOST}/services/items`]: (c) => services(hostOf(c), c.query),
    [`GET ${HOST}/containers`]: (c) => containers(hostOf(c)),
    [`GET ${HOST}/containers/list`]: (c) => containerList(hostOf(c), c.query),
    [`GET ${HOST}/containers/images`]: (c) => {
        const all = images(hostOf(c));
        return { ...collected(hostOf(c)), images: all, total: all.length } satisfies api.HostContainerImages;
    },
    [`GET ${HOST}/listeners`]: (c) => hostListeners(liveHost(c)),
};
