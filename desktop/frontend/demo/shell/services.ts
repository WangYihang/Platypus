import { type LogLine, type Service, asText } from "../world/host";
import { local, zone } from "../world/host_clock";
import { catchUp } from "../world/live";
import { DAY, HOUR, now } from "../world/time";
import { type Command, type Commands, type Context, Failure, columns, each, human, options, pause } from "./command";

/** How long ago, as systemctl says it. */
function since(unix: number): string {
    const s = Math.max(0, now() - unix);
    const span = s >= 2 * DAY ? `${Math.floor(s / DAY)} days` : s >= HOUR ? `${Math.floor(s / HOUR)}h ${Math.floor((s % HOUR) / 60)}min` : s >= 60 ? `${Math.floor(s / 60)}min ${s % 60}s` : `${s}s`;
    return `${local(unix)} ${zone()}; ${span} ago`;
}

function serviceOf(c: Context, name: string): Service {
    const service = c.host.service(name);
    if (!service) throw new Failure(`Unit ${name.includes(".") ? name : `${name}.service`} could not be found.`, 4);
    return service;
}

const STATE = { active: "\x1b[1;32mactive (running)\x1b[0m", inactive: "inactive (dead)", failed: "\x1b[1;31mfailed\x1b[0m (Result: exit-code)" };
const DOT = { active: "\x1b[1;32m●\x1b[0m", inactive: "○", failed: "\x1b[1;31m×\x1b[0m" };

function status(c: Context, name: string) {
    const s = serviceOf(c, name);
    const process = c.host.processes().find((p) => p.pid === s.pid);
    c.out(`${DOT[s.state]} ${s.name} - ${s.description}\n     Loaded: loaded (/usr/lib/systemd/system/${s.name}; enabled)\n     Active: ${STATE[s.state]} since ${since(s.since)}\n`);
    if (s.exitCode !== undefined) c.out(`    Process: (code=exited, status=${s.exitCode}${s.exitCode ? "/FAILURE" : "/SUCCESS"})\n`);
    if (process) c.out(`   Main PID: ${process.pid} (${process.name})\n     Memory: ${human(process.memory)}\n`);
    c.out(`\n${c.host.journal.filter((l) => l.unit === s.name).slice(-10).map((l) => asText(c.host, l)).join("")}`);
    return s.state === "active" ? 0 : 3;
}

const SUB = { active: "running", inactive: "dead", failed: "failed" };

function units(c: Context, only: (s: Service) => boolean) {
    const shown = c.host.services.filter(only).sort((a, b) => (a.name < b.name ? -1 : 1));
    if (shown.length > 0) c.out(columns([["UNIT", "LOAD", "ACTIVE", "SUB", "DESCRIPTION"], ...shown.map((s) => [s.name, "loaded", s.state, SUB[s.state], s.description])]));
    c.out(`\n${shown.length} loaded units listed.\n`);
}

function change(c: Context, action: string, name: string) {
    const service = serviceOf(c, name);
    if (service.name === "platypus-agent.service" && action !== "start") throw new Failure("The demo needs its agent: this terminal runs in it.");
    if (action !== "start") c.host.stop(service);
    if (action !== "stop" && !c.host.start(service)) {
        throw new Failure(`Job for ${service.name} failed because the control process exited with error code.\nSee "systemctl status ${service.name}" and "journalctl -u ${service.name}" for details.`);
    }
}

function reset(c: Context, names: string[]) {
    for (const s of names.length > 0 ? names.map((n) => serviceOf(c, n)) : c.host.services) if (s.state === "failed") c.host.forget(s);
}

const systemctl: Command = {
    help: "services: status, start, stop, restart, list-units, --failed, cat",
    run(c) {
        const { has, rest } = options(c.args, "failed no-pager all a l full type: state: t: now");
        const [action = "list-units", ...names] = rest;
        if (action === "list-units") return units(c, (s) => (has("failed") ? s.state === "failed" : has("all", "a") || s.state !== "inactive"));
        if (action === "reset-failed") return reset(c, names);
        if (action === "list-timers") return c.out(c.host.service("backup") ? `NEXT                 UNIT          ACTIVATES\nevery day 02:30 ${zone()}  backup.timer  backup.service\n` : "0 timers listed.\n");
        if (names.length === 0) throw new Failure("Too few arguments.");
        if (["start", "stop", "restart"].includes(action)) return report(c, names, (n) => change(c, action, n));
        if (action === "is-active") return report(c, names, (n) => c.out(`${serviceOf(c, n).state}\n`));
        if (action === "cat") return report(c, names, (n) => c.out(source(c, serviceOf(c, n))));
        if (action !== "status") throw new Failure(`Unknown command verb '${action}', or not part of the demo.`);
        let code = 0;
        const failed = report(c, names, (n) => void (code = status(c, n)));
        return failed || code;
    },
};

const source = (c: Context, s: Service) => {
    const file = c.files.find(`/etc/systemd/system/${s.name}`);
    const text = file?.kind === "file" && file.data ? new TextDecoder().decode(file.data) : `[Unit]\nDescription=${s.description}\n\n[Service]\nExecStart=${s.program?.command ?? ""}\n\n[Install]\nWantedBy=multi-user.target\n`;
    return `# /etc/systemd/system/${s.name}\n${text}`;
};

/** Its messages do not begin with the name of the command. */
function report(c: Context, names: string[], step: (name: string) => void): number {
    return each({ ...c, err: (text) => c.err(text.replace(`${c.name}: `, "")) }, names, step);
}

const journalctl: Command = {
    help: "read the log (-u SERVICE -n 20 -p err -f)",
    async run(c) {
        const { has, value, rest } = options(c.args, "u: n: p: f e x r k b no-pager unit: lines: priority: follow since: S:");
        if (rest.length > 0) throw new Failure(`Failed to add match '${rest[0]}': Invalid argument`);
        const unit = value("u", "unit");
        const levels = ["emerg", "alert", "crit", "err", "warning", "notice", "info", "debug"];
        const asked = value("p", "priority") ?? "debug";
        const level = levels.includes(asked) ? levels.indexOf(asked) : Number(asked);
        const wanted = (l: LogLine) => (!unit || l.unit === unit || l.unit === `${unit}.service`) && l.priority <= level;
        const all = c.host.journal.filter(wanted).slice(-Number(value("n", "lines") ?? 1000));
        if (has("r")) all.reverse();
        c.out(all.map((l) => asText(c.host, l)).join("") || "-- No entries --\n");
        if (!has("f", "follow")) return;
        let seen = c.host.journal.length;
        while (!(await pause(500, c.signal))) {
            catchUp([c.host], now());
            c.out(c.host.journal.slice(seen).filter(wanted).map((l) => asText(c.host, l)).join(""));
            seen = c.host.journal.length;
        }
        return 130;
    },
};

const ago = (unix: number) => {
    const days = Math.floor((now() - unix) / DAY);
    return days >= 2 ? `${days} days` : now() - unix > 2 * HOUR ? `${Math.floor((now() - unix) / HOUR)} hours` : now() - unix > 120 ? `${Math.floor((now() - unix) / 60)} minutes` : "a few seconds";
};

function dockerList(c: Context, all: boolean) {
    const rows = c.host.containers
        .filter((x) => all || x.state === "running")
        .map((x) => [c.host.containerID(x).slice(0, 12), x.image, `${ago(x.created)} ago`, x.state === "running" ? `Up ${ago(x.since)}` : `Exited (0) ${ago(x.since)} ago`, x.port && x.state === "running" ? `127.0.0.1:${x.port.host}->${x.port.container}/tcp` : "", x.name]);
    c.out(columns([["CONTAINER ID", "IMAGE", "CREATED", "STATUS", "PORTS", "NAMES"], ...rows]));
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

const docker: Command = {
    help: "containers: ps -a, logs -f, images, start, stop, restart",
    run(c) {
        if (c.host.containers.length === 0) throw new Failure("command not found", 127);
        const [action, ...names] = c.args;
        if (action === "ps") return dockerList(c, options(names, "a all q").has("a", "all"));
        if (action === "logs") return dockerLogs(c, names);
        if (action === "images") {
            const images = [...new Set(c.host.containers.map((x) => x.image))].map((i) => [...i.split(/:(?=[^:]+$)/), "412MB"]);
            return c.out(columns([["REPOSITORY", "TAG", "SIZE"], ...images]));
        }
        if (!["start", "stop", "restart"].includes(action ?? "")) throw new Failure(`'${action ?? ""}' is not part of the demo; it has ps, logs, images, start, stop and restart`);
        return each(c, names, (name) => {
            const container = containerOf(c, name);
            if (action !== "start") c.host.stopContainer(container);
            if (action !== "stop") c.host.startContainer(container);
            c.out(`${name}\n`);
        });
    },
};

export const serviceCommands: Commands = { systemctl, journalctl, docker };
