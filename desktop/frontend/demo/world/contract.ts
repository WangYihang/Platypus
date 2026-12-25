// What a world consists of. The engine knows no name, host or event; a world is only data
// and the few functions that lay out its files.

import type { Account } from "./accounts";
import type { WorldClock } from "./clock";
import type { Facts, Host } from "./host";
import type { Machine } from "./machines";
import type { Person } from "./people";
import type { ScheduledTask } from "./systems/windows";
import type { WindowsTexts } from "./systems/windows_texts";
import type { Visit } from "./visits";
import type { Weight } from "./watched";

/** What a program writes to its log while it runs. */
export interface Talk {
    /** The service or container. */
    by: string;
    /** Who the log names, if not the service. */
    source?: string;
    /** Where it writes, if not to the journal or the output of the container. */
    file?: string;
    /** Once in so many seconds: at a random one, or always so many after the begin. */
    every: number;
    after?: number;
    /** Also when nobody has anything to do. */
    steady?: boolean;
    priority?: number;
    say: (moment: { at: number; pick: (n: number) => number; host: Host }) => string;
}

/** What a kind of host does. */
export interface Role {
    /** Puts its services, containers and files there. */
    build: (host: Host) => void;
    /** Commands that somebody types there on a working day. */
    looks: string[];
    /** Who mostly looks after it, if not the visitor. */
    by?: Person;
    /** When there is something to do, if not when people shop. */
    hours?: "office" | "workshop";
    docker?: boolean;
    /** Everybody on the internet reaches it. */
    open?: boolean;
    talks?: Talk[];
    /** What makes its backup at night, and whether that failed last night. */
    nightly?: { command: string; user: string; failed?: boolean };
    /** Accounts that its packages bring. */
    accounts?: Account[];
    certificate?: { path: string; name: string; daysLeft: number };
    /** On Windows: its own scheduled tasks, and the accounts beside those of the people. */
    tasks?: ScheduledTask[];
    users?: { name: string; fullName: string }[];
    /** Plugins that somebody installed there for their report, without the prefix that all have. */
    plugins?: string[];
    /** Its programs with where the list has them from, its variables, and the ports that the firewall lets in. */
    programs?: [name: string, version: string, from: string, next?: string][];
    variables?: Record<string, string>;
    opened?: [rule: string, port: number][];
    /** What its services say, by port and path. */
    answers?: Record<number, Record<string, (host: Host) => string>>;
}

export type HostRow = Omit<Facts, "memory" | "bootedAt" | "installedAt"> & {
    role: string;
    memoryGB: number;
    /** So many days before today, and at which time of the place. */
    installed: [days: number, time: string];
    booted: [days: number, time: string] | number;
    /** The size of / in GB, and a second disk with its mount point, size and daily growth. */
    rootGB: number;
    data?: [mountpoint: string, gb: number, dailyGB: number];
};

export interface BackupCheck {
    id: string;
    name: string;
    path: string;
    tag: string;
    max_age_sec: number;
    min_size: number;
}

export interface ScriptData {
    who: Person;
    at: number;
    name: string;
    text: string;
    tag?: string;
    schedule?: { every: "day"; at: string; time_zone: string };
    /** Those that somebody began. */
    runs?: { who: Person; at: number }[];
}

export interface ProjectData {
    id: string;
    name: string;
    /** Hosts that reach the server through another one, which was lost last night at the time lost and came back. */
    relayed?: { through: string; instead: string; lost: number; back: number; hosts: string[]; /** Those that know no other way. */ only: string[] };
    /** Who belongs to it, the visitor first. */
    people: Person[];
    hosts: HostRow[];
    /** Its name servers, the clock it follows if they are not that, and who may use what is not for everybody. */
    network: { dns: string; ntp?: string; office: string; servers: string };
    /** What people did, by the name of the host. */
    visits: Record<string, () => Visit[]>;
    /** Files it watches beside the usual ones, and what those of the story were before. */
    watched: { path: string; severity: Weight }[];
    former: Record<string, (text: string) => string>;
    backups: BackupCheck[];
    /** A rule of its own about busy hosts, and where messages go. */
    busyRule: { name: string; tag: string };
    channel: string;
    inspection: string;
    /** Its displays on walls, whether they name the hosts, and where they are. */
    displays: { name: string; names: boolean; from: string }[];
    /** Machines in its networks without an agent. */
    machines: Machine[];
    /** Commands that ran on many hosts, the oldest first. */
    tasks: { who: Person; at: number; command: string; tag?: string }[];
    /** Times without messages about alerts, for the hosts with a tag. */
    mutes?: { who: Person; made: number; from: number; to: number; ended?: { who: Person; at: number }; tag: string; reason: string }[];
    scripts: ScriptData[];
    tunnel: { targets: [host: string, port: number][]; open?: { who: Person; through: string } };
    /** Reports that somebody made before. */
    reports: { who: Person; at: number; host: string }[];
    archived?: { name: string; ip: string; like: string; reason: string };
    /** A host whose command to install waits. */
    awaited?: { name: string; arch: string };
}

export interface IndexPlugin {
    id: string;
    name: string;
    version: string;
    entry: string;
    description: string;
    capabilities: ({ family: string } & Record<string, unknown>)[];
}

export interface World {
    /** What the page speaks when this is the world to open. */
    language: "en" | "zh";
    clock: WorldClock;
    /** What the clocks of the hosts show. */
    hostClock: { timezone: string; name: string };
    /** Its networks, each with the number that its first card has, so that no two are the same. */
    networks: Record<string, number>;
    /** What a Windows of that language says. */
    windows: WindowsTexts;
    people: Person[];
    /** An administrator, so that every page can be seen. */
    visitor: Person;
    roles: Record<string, Role>;
    projects: ProjectData[];
    /** The plugins of its own index, and who made them. */
    index: { author: string; plugins: IndexPlugin[] };
    /** The names of the tokens of the visitor. */
    tokens: [assistant: string, report: string, firstTry: string];
    /** The report on one host as a server made it a file (make/pdf.mjs), as a data: address. */
    reportPDF: { host: string; made: string; load: () => Promise<{ default: string }> };
    /** What the line at the top offers, one after the other. */
    stories: [Story, ...Story[]];
}

export interface Story {
    host: string;
    /** The page of the host where it begins. */
    page: string;
    text: string;
    solved: (h: Host) => boolean;
}
