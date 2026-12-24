import { runBackup } from "./backup";
import { changed } from "./changes";
import { hash, hex } from "./random";
import { DAY, MB, OPENED, ago, now } from "./time";
import type { Disk } from "./tree";
import { Tree } from "./tree";

/** What runs, and what it uses: cpu in percent of one core, on average. */
export interface Program {
    command: string;
    user: string;
    cpu: number;
    memory: number;
    threads?: number;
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
}

export interface Process extends Program {
    pid: number;
    ppid: number;
    name: string;
    started: number;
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
    platform: string;
    family: string;
    version: string;
    name: string;
    kernel: string;
    arch: string;
}

/** What does not change while the page is open. */
export interface Facts {
    name: string;
    role: string;
    env: string;
    system: System;
    place: Place;
    ip: string;
    cores: number;
    memory: number;
    latency: number;
    bootedAt: number;
    /** Since when nothing was heard of it. */
    offlineSince?: number;
}

const KERNEL_MEMORY = 310 * MB;

export class Host {
    readonly files: Tree;
    readonly services: Service[] = [];
    readonly containers: Container[] = [];
    readonly journal: LogLine[] = [];
    readonly tags: { key: string; value?: string }[];
    note = "";
    noteAt = ago(20 * DAY);
    private readonly shells = new Map<number, Process>();
    private lastPid = 2100;

    constructor(
        readonly facts: Facts,
        disks: Disk[],
        readonly seed: number,
    ) {
        this.files = new Tree(disks);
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

    newPid(): number {
        this.lastPid += 1 + Math.floor(hash(this.seed, this.lastPid) * 40);
        return this.lastPid;
    }

    log(unit: string, message: string, priority = 6, at = now()) {
        this.journal.push({ at, unit, message, priority });
    }

    add(service: Omit<Service, "state" | "since" | "pid"> & Partial<Service>) {
        const added: Service = { state: "active", since: this.facts.bootedAt + 9, ...service };
        if (added.state === "active" && added.program) added.pid = this.newPid();
        this.services.push(added);
        if (added.pid) this.log(added.name, `Started ${added.name} - ${added.description}.`, 6, added.since);
    }

    run(container: Omit<Container, "pid">) {
        this.containers.push({ ...container, pid: container.state === "running" ? this.newPid() : undefined });
    }

    service(name: string): Service | undefined {
        return this.services.find((s) => s.name === name || s.name === `${name}.service`);
    }

    /** Whether it runs now, or for a job whether it did its work. */
    start(service: Service): boolean {
        if (service.state === "active") return true;
        this.log(service.name, `Starting ${service.name} - ${service.description}...`);
        service.since = now();
        if (service.job) return runBackup(this, service);
        service.state = "active";
        service.pid = this.newPid();
        this.log(service.name, `Started ${service.name} - ${service.description}.`);
        changed();
        return true;
    }

    stop(service: Service) {
        if (service.state !== "active") return;
        service.state = "inactive";
        service.since = now();
        service.pid = undefined;
        this.log(service.name, `Stopped ${service.name} - ${service.description}.`);
        changed();
    }

    /** A shell that somebody opened: it is a process like the others until it is closed. */
    openShell(user: string): { pid: number; close: () => void } {
        const pid = this.newPid();
        const agent = this.service("platypus-agent")?.pid ?? 1;
        this.shells.set(pid, { pid, ppid: agent, name: "bash", command: "/bin/bash -l", user, cpu: 0, memory: 5 * MB, started: now() });
        return { pid, close: () => this.shells.delete(pid) };
    }

    processes(): Process[] {
        const first: Process = {
            pid: 1, ppid: 0, name: "systemd", command: "/sbin/init", user: "root", cpu: 0.1, memory: 13 * MB, started: this.facts.bootedAt,
        };
        const running = [
            ...this.services.map((s) => ({ ...s, started: s.since })),
            ...this.containers.map((c) => ({ ...c, started: c.since, name: undefined })),
        ];
        const programs = running.flatMap(({ pid, program, started, name }) =>
            pid && program ? [{ ...program, pid, ppid: 1, name: programName(program.command), started, service: name }] : [],
        );
        return [first, ...programs, ...this.shells.values()].sort((a, b) => a.pid - b.pid);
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

    containerID = (container: Container) => hex(`${this.id} ${container.name}`, 64);

    startContainer(container: Container) {
        if (container.state === "running") return;
        Object.assign(container, { state: "running", since: now(), pid: this.newPid() });
        changed();
    }

    stopContainer(container: Container) {
        if (container.state !== "running") return;
        Object.assign(container, { state: "exited", since: now(), pid: undefined });
        changed();
    }

    /** How busy the host is at a time, about 1 on average: by day more, and never quite even. */
    activity(at = now()): number {
        const minute = Math.floor(at / 60);
        const noise = (step: number) => {
            const [from, part] = [Math.floor(minute / step), (minute % step) / step];
            return hash(this.seed, step, from) * (1 - part) + hash(this.seed, step, from + 1) * part;
        };
        const day = 1 + 0.35 * Math.sin(((at / 3600 - 8) / 24) * 2 * Math.PI);
        return day * (0.6 + 0.35 * noise(45) + 0.25 * noise(7) + 0.2 * noise(1));
    }

    /** In percent of all cores. */
    cpuPercent(at = now()): number {
        const cores = this.processes().reduce((sum, p) => sum + p.cpu, 0) / this.facts.cores;
        return Math.min(100, 0.8 + cores * this.activity(at));
    }

    memoryUsed(at = now()): number {
        const used = KERNEL_MEMORY + this.processes().reduce((sum, p) => sum + p.memory, 0);
        // The past had a little less or more; now it is what the processes add up to.
        const drift = 1 + 0.04 * Math.sin(at / 9000 + this.seed) * Math.min(1, Math.max(0, OPENED - at) / 3600);
        return Math.min(this.facts.memory, used * drift);
    }

    load(at = now()): number {
        return (this.cpuPercent(at) / 100) * this.facts.cores * 1.08;
    }

    /** The file system that is fullest. */
    fullest(): { disk: Disk; percent: number } {
        return this.files.disks.map((disk) => ({ disk, percent: (this.files.used(disk) / disk.total) * 100 })).sort((a, b) => b.percent - a.percent)[0]!;
    }

    lastSeen = () => (this.facts.offlineSince ?? now() - 2);
}

const programName = (command: string) => command.split(" ")[0]!.replace(/:$/, "").split("/").pop()!;
