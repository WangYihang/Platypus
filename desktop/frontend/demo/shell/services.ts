import { type LogLine, type Service, asText } from "../world/host";
import { local, zone } from "../world/host_clock";
import { catchUp } from "../world/live";
import { NGINX, complaint, nginxOf } from "../world/nginx";
import { packageOf } from "../world/packages";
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

/** It goes on as it was when its configuration is wrong. */
function reload(c: Context, name: string) {
    const service = serviceOf(c, name);
    if (service.state !== "active") throw new Failure(`${service.name} is not active, cannot reload.`);
    const wrong = service.check?.(c.host);
    c.host.log(service.name, wrong ?? `Reloaded ${service.name} - ${service.description}.`, wrong ? 3 : 6);
    if (wrong) throw new Failure(`Job for ${service.name} failed because the control process exited with error code.\nSee "systemctl status ${service.name}" and "journalctl -u ${service.name}" for details.`);
}

function reset(c: Context, names: string[]) {
    for (const s of names.length > 0 ? names.map((n) => serviceOf(c, n)) : c.host.services) if (s.state === "failed") c.host.forget(s);
}

const systemctl: Command = {
    help: "services: status, start, stop, restart, reload, list-units, --failed, cat",
    run(c) {
        const { has, rest } = options(c.args, "failed no-pager all a l full type: state: t: now");
        const [action = "list-units", ...names] = rest;
        if (action === "list-units") return units(c, (s) => (has("failed") ? s.state === "failed" : has("all", "a") || s.state !== "inactive"));
        if (action === "reset-failed") return reset(c, names);
        if (action === "list-timers") return c.out(c.host.service("backup") ? `NEXT                 UNIT          ACTIVATES\nevery day 02:30 ${zone()}  backup.timer  backup.service\n` : "0 timers listed.\n");
        if (names.length === 0) throw new Failure("Too few arguments.");
        if (["start", "stop", "restart"].includes(action)) return report(c, names, (n) => change(c, action, n));
        if (action === "reload") return report(c, names, (n) => reload(c, n));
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

const nginx: Command = {
    help: "test the configuration (-t), say the version (-v), or read it again (-s reload)",
    run(c) {
        const version = packageOf(c.host, "nginx")?.version.replace(/^\d+:|-.*$/g, "");
        if (!version) throw new Failure("command not found", 127);
        const [asked, what] = c.args;
        if (asked === "-v") return c.err(`nginx version: nginx/${version}\n`);
        if (asked === "-s" && what === "reload") return reload(c, "nginx");
        if (asked !== "-t") throw new Failure(`${asked ?? "to start it without systemd"} is not part of the demo`);
        const { problem } = nginxOf(c.host);
        if (problem) c.err(complaint(problem));
        else c.err(`nginx: the configuration file ${NGINX} syntax is ok\n`);
        c.err(`nginx: configuration file ${NGINX} test ${problem ? "failed" : "is successful"}\n`);
        return problem ? 1 : 0;
    },
};

export const serviceCommands: Commands = { systemctl, journalctl, nginx };
