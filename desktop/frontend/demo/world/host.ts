import type { HostOS } from "@/lib/hostSystem";

import type { ProjectData, Role } from "./contract";
import { runBackup } from "./parts/backup";
import { changed } from "./changes";
import { world } from "./current";
import { midnight, sinceMidnight, stamp } from "./host_clock";
import type { Distribution } from "./distributions/distribution";
import { hash, hashOf, hex } from "./random";
import { BACKUP_AT, BACKUP_TAKES, type Rhythm, drift, rhythm, unrest } from "./rhythm";
import { KINDS } from "./systems/kinds";
import { DAY, HOUR, MB, MINUTE, OPENED, ago, now } from "./time";
import type { Disk } from "./tree";
import { Tree } from "./tree";
import type { Failure, Visit } from "./visits";

/** What runs, and what it uses: cpu in percent of one core, on average. */
export interface Program {
    command: string;
    user: string;
    cpu: number;
    memory: number;
    threads?: number;
    /** What makes its curve another one. */
    salt?: number;
    /** Processes that it starts at once, and that do its work. */
    workers?: Omit<Program, "workers" | "salt">[];
}

export interface Port {
    port: number;
    protocol?: "tcp" | "udp";
    /** Only for the host itself. */
    local?: boolean;
}

export interface Service {
    name: string;
    description: string;
    state: "active" | "inactive" | "failed";
    since: number;
    program?: Program;
    pid?: number;
    ports?: Port[];
    exitCode?: number;
    /** What keeps it from starting, as it says it itself. */
    check?: (h: Host) => string | undefined;
    /** As Windows has it. */
    starts?: "automatic" | "manual" | "disabled";
    /** A job that a timer starts, and that ends by itself. */
    job?: "backup";
}

export interface Container {
    name: string;
    image: string;
    state: "running" | "exited";
    created: number;
    since: number;
    program: Program;
    pid?: number;
    port?: { host: number; container: number };
    /** Where its compose file is. */
    folder: string;
    /** What it wrote, and what it says when it begins and ends. */
    log?: LogLine[];
    says?: { start: string; stop: string };
}

export interface Process extends Program {
    pid: number;
    ppid: number;
    name: string;
    started: number;
    /** Its share of one core at the moment, in percent. */
    busy: number;
    service?: string;
}

export interface LogLine {
    at: number;
    unit: string;
    message: string;
    /** As in syslog: 3 is an error, 6 information. */
    priority: number;
}

export interface Place {
    city: string;
    province: string;
    country: string;
    code: string;
    lat: number;
    lon: number;
    timezone: string;
}

export interface System {
    os: HostOS;
    platform: string;
    family: string;
    version: string;
    name: string;
    kernel: string;
    arch: string;
    /** Of Linux. */
    distribution?: Distribution;
}

/** A line of the journal as text, as journalctl and /var/log/syslog have it. */
export const asText = (h: Host, l: LogLine) => `${stamp(l.at)} ${h.facts.name} ${l.unit.replace(/\.service$/, "")}: ${l.message}\n`;

/** What does not change while the page is open. */
export interface Facts {
    name: string;
    role: string;
    env: string;
    system: System;
    place: Place;
    ip: string;
    /** Of the router in front of it, if it has no address of its own on the internet. */
    publicIP?: string;
    cores: number;
    memory: number;
    latency: number;
    installedAt: number;
    bootedAt: number;
    /** A machine of its own, and its model. In a rack it has a RAID, of which a disk may be missing. */
    hardware?: { vendor: string; model: string; cpu: string; rack?: boolean; diskFailed?: number };
    /** Since when nothing was heard of it. */
    offlineSince?: number;
    /** sshd takes passwords since then, and somebody guesses them. */
    passwordsSince?: number;
    /** Its processor has a weakness; perhaps somebody said why that is all right. */
    mds?: { accepted?: string };
    /** Windows: an old device still needs SMBv1. */
    smb1?: boolean;
    /** Windows: this account is signed in as it starts, with a password that anybody there can read. */
    autologon?: string;
    /** Windows: the update that waits elsewhere is installed. */
    patched?: boolean;
    /** Somebody went through its settings by hand. */
    hardened?: boolean;
    updatesByHand?: boolean;
    /** The line of the place failed for a while. */
    lineFailed?: boolean;
    /** Containers that got a new version. */
    deployed?: { at: number; containers: string[]; from: string; to: string };
}

/** What the systems write when a service starts, runs and stops. */
const SAID: Record<HostOS, (s: Service) => [starting: string, started: string, stopped: string]> = {
    linux: ({ name, description }) => [`Starting ${name} - ${description}...`, `Started ${name} - ${description}.`, `Stopped ${name} - ${description}.`],
    windows: ({ description }) => ["", world.windows.running(description), world.windows.stopped(description)],
    darwin: ({ name }) => ["", `Successfully spawned ${name.split(".").pop()} because launch job demand`, `service inactive: ${name}`],
};
const SAYS: Record<HostOS, (s: Service) => string> = { linux: (s) => s.name, windows: () => "Service Control Manager", darwin: () => "launchd" };

export class Host {
    readonly files: Tree;
    readonly services: Service[] = [];
    readonly containers: Container[] = [];
    readonly journal: LogLine[] = [];
    /** Processes that no service is; without any there is one like that of systemd. */
    readonly roots: Omit<Process, "busy">[] = [];
    readonly tags: { key: string; value?: string }[];
    /** Who was here before the page was opened, and who tried to be. */
    visits: Visit[] = [];
    failures: Failure[] = [];
    note = "";
    noteAt = ago(20 * DAY);
    /** Who wrote it, if not the visitor. */
    noteBy?: string;
    /** Until when its logs are written; live.ts goes on from there. */
    toldUntil = 0;
    /** What somebody can change that is in no file. */
    readonly settings = new Map<string, string>();
    private readonly shells = new Map<number, Process>();
    private lastPid = 430;
    private readonly pids = new Set<number>();

    private readonly rhythm: Rhythm;

    constructor(
        readonly facts: Facts,
        disks: Disk[],
        readonly seed: number,
        readonly role: Role,
        readonly project: ProjectData,
    ) {
        this.rhythm = rhythm(seed, role.hours ?? "shop", facts.place.timezone);
        this.files = new Tree(disks, facts.installedAt);
        this.tags = [
            { key: "env", value: facts.env },
            { key: "role", value: facts.role },
        ];
    }

    get id() {
        return `host-${this.facts.name}`;
    }

    get agentID() {
        return `agent-${this.facts.name}`;
    }

    get online() {
        return this.facts.offlineSince === undefined;
    }

    private uneven = (text: string, n: number) => hashOf(text, this.seed, n);

    /** What a program uses is not the same on any two hosts. */
    private measured = (p: Program): Program => ({ ...p, workers: p.workers?.map((w, i) => this.measured({ ...w, salt: i })), salt: Math.floor(this.uneven(p.command, 4 + 10 * (p.salt ?? 0)) * 1e9), cpu: p.cpu * (0.8 + 0.4 * this.uneven(p.command, 2 + 10 * (p.salt ?? 0))), memory: Math.round(p.memory * (0.9 + 0.16 * this.uneven(p.command, 3))) });

    get os(): HostOS {
        return this.facts.system.os;
    }

    get linux() {
        return this.os === "linux";
    }

    /** Those with dnf and rpm: they also differ in a few names. */
    get rpm() {
        return !!this.facts.system.distribution?.rpm;
    }

    get kind() {
        return KINDS[this.os];
    }

    /** The name of the service for ssh is not the same everywhere. */
    get sshd() {
        return this.rpm ? "sshd.service" : "ssh.service";
    }

    /** What an account typed, the oldest first: through Platypus everybody is who the agent runs as. */
    typed(account: string): { at: number; command: string; visit: Visit }[] {
        return this.visits.filter((v) => (v.via === "platypus" ? this.kind.user : v.who.account) === account).flatMap((visit) => visit.steps.map(({ at, command }) => ({ at, command, visit })));
    }

    newPid(since = now(), { workers = [] }: Partial<Program> = {}): number {
        // What the system starts with comes one after the other.
        const early = since - this.facts.bootedAt < MINUTE;
        let pid = early ? (Math.floor(this.lastPid / this.step) + 1 + Math.floor(hash(this.seed, this.lastPid) * 40)) * this.step : this.pidAt(since);
        const own = () => Array.from({ length: workers.length + 1 }, (_, i) => pid + i * this.step);
        while (own().some((p) => this.pids.has(p))) pid += this.step;
        for (const p of own()) this.pids.add(p);
        if (early) this.lastPid = own().at(-1)!;
        return pid;
    }

    /** Those of Windows can be divided by four. */
    private get step() {
        return this.os === "windows" ? 4 : 1;
    }

    /** The number that a process gets which starts then: they go up, a Mac begins again, and Windows takes a free one. */
    private pidAt(at: number): number {
        const age = Math.floor(at - this.facts.bootedAt);
        if (this.os === "windows") return 4 * (700 + Math.floor(hash(this.seed, age) * 2600));
        const pid = 2600 + Math.floor(age * (0.02 + 0.04 * hash(this.seed, 31)));
        return this.os === "darwin" ? 500 + (pid % 99_000) : pid;
    }

    log(unit: string, message: string, priority = 6, at = now()) {
        const line = { at, unit, message, priority };
        this.journal.push(line);
        if (this.linux && unit !== this.sshd) this.files.append(this.syslog, asText(this, line), at);
    }

    /** Where the journal is also a file; what sshd says is in one of its own. */
    get syslog() {
        return this.rpm ? "/var/log/messages" : "/var/log/syslog";
    }

    add(service: Omit<Service, "state" | "since" | "pid"> & Partial<Service>) {
        const added: Service = { state: "active", since: this.facts.bootedAt + 7 + Math.floor(9 * this.uneven(service.name, 1)), ...service };
        added.program = added.program && this.measured(added.program);
        if (added.state === "active" && added.program) added.pid = this.newPid(added.since, added.program);
        this.services.push(added);
        if (added.pid) this.tell(added, 1, added.since);
    }

    private tell(service: Service, what: 0 | 1 | 2, at = now()) {
        const text = SAID[this.os](service)[what];
        if (text) this.log(SAYS[this.os](service), text, 6, at);
    }

    run(container: Omit<Container, "pid">) {
        this.containers.push({ ...container, program: this.measured(container.program), pid: container.state === "running" ? this.newPid(container.since, container.program) : undefined });
    }

    service(name: string): Service | undefined {
        return this.services.find((s) => s.name === name || s.name === `${name}.service`);
    }

    /** The process of Platypus itself. */
    get agentPid() {
        return this.service(this.kind.agent)?.pid ?? this.roots.find((p) => p.name === this.kind.agent)?.pid;
    }

    /** Whether it runs now, or for a job whether it did its work. */
    start(service: Service): boolean {
        if (service.state === "active") return true;
        this.tell(service, 0);
        service.since = now();
        if (service.job) return runBackup(this, service);
        const wrong = service.check?.(this);
        if (wrong) {
            this.log(service.name, wrong, 3);
            Object.assign(service, { state: "failed", exitCode: 1 });
            changed();
            return false;
        }
        service.exitCode = undefined;
        service.state = "active";
        service.pid = this.newPid(now(), service.program);
        this.tell(service, 1);
        changed();
        return true;
    }

    stop(service: Service) {
        if (service.state !== "active") return;
        service.state = "inactive";
        service.since = now();
        service.pid = undefined;
        this.tell(service, 2);
        changed();
    }

    /** A shell that somebody opened: it is a process like the others until it is closed. */
    openShell(user: string): { pid: number; close: () => void } {
        const pid = this.newPid();
        const { login, shell } = this.kind;
        this.shells.set(pid, { pid, ppid: this.agentPid ?? 1, name: programName(shell), command: login, user, cpu: 0, busy: 0, memory: 5 * MB, started: now() });
        return { pid, close: () => this.shells.delete(pid) };
    }

    /** What runs, and how busy it is at a time. */
    processes(at = now()): Process[] {
        const systemd = { pid: 1, ppid: 0, name: "systemd", command: "/sbin/init", user: "root", cpu: 0.07, memory: 13 * MB, started: this.facts.bootedAt };
        const roots: Omit<Process, "busy">[] = this.roots.length > 0 ? this.roots : [systemd];
        // On Windows the last of them starts the services, elsewhere the first process does.
        const parent = this.os === "windows" ? roots.at(-1)!.pid : 1;
        const running = [
            ...this.services.map((s) => ({ ...s, started: s.since })),
            ...this.containers.map((c) => ({ ...c, started: c.since, name: undefined })),
        ];
        const programs = running.flatMap(({ pid, program, started, name }) =>
            pid && program
                ? [{ ...program, pid, ppid: parent }, ...(program.workers ?? []).map((w, i) => ({ ...w, pid: pid + (i + 1) * this.step, ppid: pid }))].map((p) => ({ ...p, name: programName(p.command), started, service: name }))
                : [],
        );
        const visits = this.activity(at);
        const live = [...roots, ...programs].map((p: Omit<Process, "busy">) => ({ ...p, busy: p.cpu * visits * unrest(p.salt ?? 1, at), memory: p.memory * (1 + 0.05 * drift(p.salt ?? 1, at, 45)) }));
        return [...live, ...this.jobs(at), ...this.shells.values()].sort((a, b) => a.pid - b.pid);
    }

    /** What cron or a timer started, for as long as it takes. */
    private jobs(at: number): Process[] {
        const jobs: Process[] = [];
        if (!this.linux) return jobs;
        const start = (began: number, busy: number, command: string, user: string, memory: number) =>
            busy > 0 && jobs.push({ pid: this.pidAt(began), ppid: 1, name: programName(command), command, user, cpu: busy, busy, memory, started: began });
        start(Math.floor(at / HOUR) * HOUR + 17 * MINUTE + 1, 5 * this.facts.cores * this.rhythm.hourly(at), "run-parts --report /etc/cron.hourly", "root", 3 * MB);
        const { command = "", user = "" } = this.role.nightly ?? {};
        start(midnight(at) + BACKUP_AT, 55 * this.backingUp(at), command, user, 38 * MB);
        return jobs;
    }

    kill(pid: number): boolean {
        const service = this.services.find((s) => s.pid === pid);
        if (service) this.stop(service);
        const container = this.containers.find((c) => c.pid === pid);
        if (container) this.stopContainer(container);
        return !!service || !!container;
    }

    /** A failure that nobody wants to see any more. */
    forget(service: Service) {
        service.state = "inactive";
        changed();
    }

    containerID = (container: Container) => hex(`${this.id} ${container.name} ${container.image}`, 64);

    startContainer(container: Container) {
        if (container.state === "running") return;
        Object.assign(container, { state: "running", since: now(), pid: this.newPid(now(), container.program) });
        this.containerSays(container, container.says?.start);
        changed();
    }

    /** As compose does it: a container whose image is another one now is made anew. */
    replaceContainer(container: Container, image: string) {
        if (container.image !== image) {
            this.stopContainer(container);
            Object.assign(container, { image, created: now(), log: [] });
        }
        this.startContainer(container);
    }

    stopContainer(container: Container) {
        if (container.state !== "running") return;
        this.containerSays(container, container.says?.stop);
        Object.assign(container, { state: "exited", since: now(), pid: undefined });
        changed();
    }

    private containerSays(container: Container, message?: string) {
        if (message) container.log = [...(container.log ?? []), { at: now(), unit: "", message, priority: 6 }];
    }

    /** How busy the host is at a time, about 1 on average. */
    activity = (at = now()): number => this.rhythm.visits(at);

    /** From 0 to 1, how hard the nightly backup is at work. The one that failed ended at once. */
    backingUp(at = now()): number {
        const since = sinceMidnight(at) - BACKUP_AT;
        if (!this.role.nightly || since < 0 || since > BACKUP_TAKES) return 0;
        return this.role.nightly.failed && OPENED - at < DAY ? 0 : 0.75 + 0.25 * hash(this.seed, 8, Math.floor(at / 60));
    }

    /** In percent of all cores: what its processes take together. */
    cpuPercent = (at = now()): number => Math.min(100, 0.8 + this.processes(at).reduce((sum, p) => sum + p.busy, 0) / this.facts.cores);

    memoryUsed(at = now()): number {
        const used = this.kind.memory * MB + this.processes(at).reduce((sum, p) => sum + p.memory, 0);
        // The past had less or more, as there was more to do; now it is what the processes add up to.
        const past = Math.min(1, Math.max(0, OPENED - at) / (3 * HOUR));
        const slow = [0, 1, 2, 3].reduce((sum, i) => sum + this.activity(at - i * 900), 0) / 4;
        return Math.min(this.facts.memory, used * (1 + past * (0.035 * Math.min(2.5, slow) - 0.05)));
    }

    /** How many programs wanted a core, on average over so many minutes. */
    load(minutes = 1, at = now()): number {
        const percent = [0.1, 0.45, 0.8].reduce((sum, part) => sum + this.cpuPercent(Math.floor(at - part * minutes * MINUTE)), 0) / 3;
        return (percent / 100) * this.facts.cores * 1.08;
    }

    /** The way to it and back in milliseconds, asked every 20 seconds. */
    latency(at = now()): number {
        const slot = Math.floor(at / 20);
        return this.facts.latency * (0.98 + 0.05 * hash(this.seed, 21, slot)) + 9 * hash(this.seed, 22, slot) ** 7;
    }

    /** The file system that is fullest. */
    fullest(): { disk: Disk; percent: number } {
        return this.files.disks.map((disk) => ({ disk, percent: (this.files.used(disk) / disk.total) * 100 })).sort((a, b) => b.percent - a.percent)[0]!;
    }

    /** Its agent says every 20 seconds that it is there, and every minute how much it uses. */
    lastSeen = () => this.facts.offlineSince ?? now() - ((now() + this.seed * 7) % 20);
    measuredAt = () => this.facts.offlineSince ?? now() - ((now() + this.seed * 13) % MINUTE);
}

const programName = (command: string) => /^(?:"([^"]+)"|(\S+))/.exec(command)!.slice(1).find(Boolean)!.replace(/:$|[[\]]/g, "").split(/[/\\]/).pop()!;
