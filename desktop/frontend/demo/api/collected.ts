import type * as api from "@/lib/api/schema.gen";

import type { Container, Host, Service } from "../world/host";
import { packageOf } from "../world/packages";
import { hex } from "../world/random";
import { GB, HOUR, iso } from "../world/time";
import { type Audit, auditRoutes, collected } from "./audits";
import { countSeverities } from "./findings";
import { listeners } from "./listeners";
import { HOST, type Routes, hostOf, liveHost } from "./server";

export const failedServices = (h: Host) => h.services.filter((s) => s.state === "failed");

const service = (s: Service): api.Service => ({
    type: "service", name: s.name, load: "loaded", active: s.state, sub: { active: "running", inactive: "dead", failed: "failed" }[s.state], changed_at_unix: s.since, exit_code: s.exitCode,
    ...(s.state === "failed" && { result: "exit-code", last_good_unix: s.since - 24 * HOUR, flags: [{ flag: "service_failed", severity: "high" as const }] }),
});

export const services: Audit<api.Service> = { name: "services", path: "services", list: "items", items: (h) => h.services.map(service), type: (s) => s.type, evidence: (s) => s.name };

export const imageID = (image: string) => hex(image, 64);

function container(h: Host, c: Container, seq: number): api.Container {
    return {
        seq, id: h.containerID(c), name: c.name, image: c.image, image_id: `sha256:${imageID(c.image)}`, state: c.state, command: c.program.command, runtime: "docker", user: c.program.user,
        created: iso(c.created), started: iso(c.state === "running" ? c.since : c.created), finished: c.state === "running" ? "" : iso(c.since), restart: "unless-stopped", networks: [`${c.folder.split("/").pop()}_default`],
        ports: c.port ? [{ container_port: c.port.container, host_port: c.port.host, host_ip: "127.0.0.1", protocol: "tcp" }] : [],
        cap_add: [], cap_drop: [], devices: [], flags: [], host_namespaces: [], labels: [], mounts: [], privileged: false, read_only_rootfs: false, security: [],
    };
}

function containers(h: Host): api.HostContainers {
    const states = Map.groupBy(h.containers, (c) => c.state);
    return {
        ...collected(h), project_id: h.project.id, policy_mode: "masked", findings: [], warnings: [], containers_total: h.containers.length, images_total: images(h).length,
        states: Object.fromEntries([...states].map(([state, all]) => [state, all.length])),
        runtimes: [h.containers.length > 0 ? { runtime: "docker", status: "ok", version: (packageOf(h, "docker.io") ?? packageOf(h, "moby"))?.version.split("-")[0] } : { runtime: "docker", status: "missing" }],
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

function hostListeners(h: Host): api.HostListeners {
    const all = listeners(h);
    return { host_id: h.id, listeners: all, total: all.length, owners_supported: true, unreadable_processes: 0, redaction: "policy" };
}

export const collectedRoutes: Routes = {
    ...auditRoutes(services),
    [`POST ${HOST}/containers/refresh`]: (c) => ({ containers: hostOf(c).containers.length, images: images(hostOf(c)).length, findings: countSeverities([]) }),
    [`GET ${HOST}/containers`]: (c) => containers(hostOf(c)),
    [`GET ${HOST}/containers/list`]: (c) => containerList(hostOf(c), c.query),
    [`GET ${HOST}/containers/images`]: (c) => {
        const all = images(hostOf(c));
        return { ...collected(hostOf(c)), images: all, total: all.length } satisfies api.HostContainerImages;
    },
    [`GET ${HOST}/listeners`]: (c) => hostListeners(liveHost(c)),
};
