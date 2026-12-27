import type * as api from "@/lib/api/schema.gen";

import type { Container, Host } from "../world/host";
import { packageOf } from "../world/packages";
import { hex } from "../world/random";
import { GB, HOUR, iso } from "../world/time";
import { act } from "./at_work";
import { collectNow, collected, readAgain } from "./audits";
import { type Call, HOST, type Routes, hostOf, liveHost, notFound } from "./server";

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

function containerOf(c: Call): [Host, Container] {
    const host = liveHost(c);
    const found = host.containers.find((x) => host.containerID(x) === c.at.container);
    if (!found) throw notFound("container");
    return [host, found];
}

/** The last lines that it wrote, or those from the time of the last one that somebody has. */
function logs(c: Call): api.ContainerLogs {
    const [, { log = [] }] = containerOf(c);
    const since = Date.parse(c.query.get("since") ?? "") || 0;
    const lines = log.filter((l) => l.at * 1000 >= since).slice(-(Number(c.query.get("lines")) || 200));
    return { lines: lines.map((l) => ({ time: iso(l.at), text: l.message, ...(l.priority < 5 && { stderr: true }) })), incomplete: false, too_large: false, masked_values: 0 };
}

const doing = (action: "start" | "stop" | "restart") => (c: Call): Promise<api.ContainerActionResult> => {
    const [host, found] = containerOf(c);
    return act(host, { kind: "container", target: host.containerID(found), action }, found.name, () => {
        if (action !== "start") host.stopContainer(found);
        if (action !== "stop") host.startContainer(found);
        collectNow(host);
        return { state: found.state };
    });
};

export const containerRoutes: Routes = {
    [`POST ${HOST}/containers/refresh`]: readAgain,
    [`GET ${HOST}/containers`]: (c) => containers(hostOf(c)),
    [`GET ${HOST}/containers/list`]: (c) => containerList(hostOf(c), c.query),
    [`GET ${HOST}/containers/images`]: (c) => {
        const all = images(hostOf(c));
        return { ...collected(hostOf(c)), images: all, total: all.length } satisfies api.HostContainerImages;
    },
    [`GET ${HOST}/containers/:container/logs`]: logs,
    [`POST ${HOST}/containers/:container/start`]: doing("start"),
    [`POST ${HOST}/containers/:container/stop`]: doing("stop"),
    [`POST ${HOST}/containers/:container/restart`]: doing("restart"),
};
