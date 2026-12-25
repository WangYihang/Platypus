import { textOf, resolvePath } from "../world/files";
import type { Container } from "../world/host";
import { catchUp } from "../world/live";
import { pulled, started } from "../world/parts/deploy";
import { DAY, HOUR, now } from "../world/time";
import { fleet } from "../world/world";
import { type Command, type Commands, type Context, Failure, columns, each, options, pause } from "./command";

const ago = (unix: number) => {
    const days = Math.floor((now() - unix) / DAY);
    return days >= 2 ? `${days} days` : now() - unix > 2 * HOUR ? `${Math.floor((now() - unix) / HOUR)} hours` : now() - unix > 120 ? `${Math.floor((now() - unix) / 60)} minutes` : "a few seconds";
};

function dockerList(c: Context, all: boolean, wanted: (x: Container) => boolean = () => true, format?: string) {
    const rows = c.host.containers.filter((x) => wanted(x) && (all || x.state === "running")).map((x) => ({
        ID: c.host.containerID(x).slice(0, 12), Image: x.image, RunningFor: `${ago(x.created)} ago`, Status: x.state === "running" ? `Up ${ago(x.since)}` : `Exited (0) ${ago(x.since)} ago`,
        Ports: x.port && x.state === "running" ? `127.0.0.1:${x.port.host}->${x.port.container}/tcp` : "", Names: x.name, State: x.state as string,
    }));
    if (format) return c.out(rows.map((row) => `${format.replace(/\{\{ *\.(\w+) *\}\}/g, (all, name: string) => row[name as keyof typeof row] ?? all).replaceAll("\\t", "\t")}\n`).join(""));
    c.out(columns([["CONTAINER ID", "IMAGE", "CREATED", "STATUS", "PORTS", "NAMES"], ...rows.map((r) => [r.ID, r.Image, r.RunningFor, r.Status, r.Ports, r.Names])]));
}

async function dockerLogs(c: Context, args: string[]) {
    const { has, value, rest } = options(args, "f follow n: tail: since: t");
    const container = containerOf(c, rest[0] ?? "");
    const all = () => container.log ?? [];
    c.out(all().slice(-Number(value("n", "tail") ?? 200)).map((l) => `${l.message}\n`).join(""));
    if (!has("f", "follow")) return;
    let seen = all().length;
    while (!(await pause(500, c.signal))) {
        catchUp([c.host], now());
        c.out(all().slice(seen).map((l) => `${l.message}\n`).join(""));
        seen = all().length;
    }
    return 130;
}

function containerOf(c: Context, name: string) {
    const container = c.host.containers.find((x) => x.name === name || (name && c.host.containerID(x).startsWith(name)));
    if (!container) throw new Failure(`Error response from daemon: No such container: ${name}`);
    return container;
}

interface ComposeService {
    service: string;
    image: string;
    container: Container | undefined;
}

/** The services of the compose file in this folder, as it is now. */
function composeServices(c: Context): ComposeService[] {
    const file = c.files.find(resolvePath("compose.yaml", c.cwd));
    if (file?.kind !== "file") throw new Failure("no configuration file provided: not found");
    return textOf(file).split(/^ {2}(?=\w)/m).slice(1).flatMap((block) => {
        const [service = ""] = block.split(":");
        const image = /^ +image: *(\S+)/m.exec(block)?.[1];
        const name = /^ +container_name: *(\S+)/m.exec(block)?.[1] ?? service;
        return image ? [{ service, image, container: c.host.containers.find((x) => x.name === name) }] : [];
    });
}

/** Only what some host already runs is in the registry. */
function pull(services: ComposeService[]) {
    const known = new Set(fleet.flatMap((h) => h.containers.map((x) => x.image)));
    for (const { image } of services) if (!known.has(image)) throw new Failure(`Error response from daemon: manifest for ${image} not found: manifest unknown`);
}

function compose(c: Context, args: string[]) {
    const [action, ...flags] = args;
    const services = composeServices(c);
    const names = services.map((s) => s.container?.name ?? s.service);
    if (action === "ps") return dockerList(c, flags.includes("-a"), (x) => names.includes(x.name));
    if (action === "pull") {
        pull(services);
        return flags.some((f) => /^(-q|--quiet)$/.test(f)) ? undefined : c.out(pulled(services.map((s) => s.service)));
    }
    if (action !== "up" || !flags.some((f) => /^(-d|--detach)$/.test(f))) throw new Failure("of compose the demo has ps, pull and up -d");
    pull(services);
    for (const { image, container } of services) if (container) c.host.replaceContainer(container, image);
    c.out(started(names));
}

const docker: Command = {
    help: "containers: ps -a, logs -f, images, start, stop, restart, compose",
    run(c) {
        if (c.host.containers.length === 0) throw new Failure("command not found", 127);
        const [action, ...names] = c.args;
        if (action === "ps") {
            const { has, value } = options(names, "a all q format:");
            return dockerList(c, has("a", "all"), undefined, value("format"));
        }
        if (action === "logs") return dockerLogs(c, names);
        if (action === "compose") return compose(c, names);
        if (action === "images") {
            const images = [...new Set(c.host.containers.map((x) => x.image))].map((i) => [...i.split(/:(?=[^:]+$)/), "412MB"]);
            return c.out(columns([["REPOSITORY", "TAG", "SIZE"], ...images]));
        }
        if (!["start", "stop", "restart"].includes(action ?? "")) throw new Failure(`'${action ?? ""}' is not part of the demo; it has ps, logs, images, start, stop, restart and compose`);
        return each(c, names, (name) => {
            const container = containerOf(c, name);
            if (action !== "start") c.host.stopContainer(container);
            if (action !== "stop") c.host.startContainer(container);
            c.out(`${name}\n`);
        });
    },
};

export const dockerCommands: Commands = { docker };
