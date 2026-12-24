import { UIDS, groupsOf, usersOf } from "../world/accounts";
import { stamp } from "../world/base";
import type { Process } from "../world/host";
import { DAY, HOUR, MINUTE, now } from "../world/time";
import { type Command, type Commands, type Context, Failure, columns, each, human, options } from "./command";

const KB = 1024;

/** The part of the CPU a process used just now, and altogether as minutes:seconds. */
function cpuOf(c: Context, p: Process): { percent: string; time: string } {
    const seconds = Math.floor(((now() - p.started) * p.cpu) / 100);
    return { percent: (p.cpu * c.host.activity()).toFixed(1), time: `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}` };
}

const memory = (c: Context, p: Process) => ((p.memory / c.host.facts.memory) * 100).toFixed(1);
const started = (unix: number) => (now() - unix > DAY ? stamp(unix).slice(0, 6).replace(" ", "") : stamp(unix).slice(-8, -3));

/** The processes, with the command that shows them: that one runs too. */
function processes(c: Context): Process[] {
    const shell = c.host.processes().find((p) => String(p.pid) === c.env.get("$"));
    const self: Process = { pid: c.host.newPid(), ppid: shell?.pid ?? 1, name: c.name, command: [c.name, ...c.args].join(" "), user: "root", cpu: 0, memory: 4e6, started: now() };
    return [...c.host.processes(), self];
}

const ps: Command = {
    help: "list the processes (aux, -ef)",
    run(c) {
        const asked = c.args.join("").replace(/^-/, "");
        const shell = Number(c.env.get("$"));
        const all = processes(c);
        if (asked.includes("u")) {
            const rows = all.map((p) => {
                const { percent, time } = cpuOf(c, p);
                return [p.user, String(p.pid), percent, memory(c, p), String(Math.round((p.memory * 2.6) / KB)), String(Math.round(p.memory / KB)), "?", p.cpu * c.host.activity() > 50 ? "Rl" : "Ss", started(p.started), time, p.command];
            });
            return c.out(columns([["USER", "PID", "%CPU", "%MEM", "VSZ", "RSS", "TTY", "STAT", "START", "TIME", "COMMAND"], ...rows], [1, 2, 3, 4, 5, 9]));
        }
        if (/[eA]/.test(asked)) {
            const rows = all.map((p) => [p.user, String(p.pid), String(p.ppid), "0", started(p.started), "?", cpuOf(c, p).time, p.command]);
            return c.out(columns([["UID", "PID", "PPID", "C", "STIME", "TTY", "TIME", "CMD"], ...rows], [1, 2, 3, 6]));
        }
        const own = all.filter((p) => p.pid === shell || p.ppid === shell);
        c.out(columns([["PID", "TTY", "TIME", "CMD"], ...own.map((p) => [String(p.pid), "pts/0", "00:00:00", p.name])], [0, 2]));
    },
};

function duration(seconds: number): string {
    const days = Math.floor(seconds / DAY);
    const [hours, minutes] = [Math.floor((seconds % DAY) / HOUR), Math.floor((seconds % HOUR) / MINUTE)];
    const time = hours > 0 ? `${hours}:${String(minutes).padStart(2, "0")}` : `${minutes} min`;
    return days > 0 ? `${days} day${days > 1 ? "s" : ""}, ${time}` : time;
}

const loads = (c: Context) => [0, 300, 900].map((s) => c.host.load(now() - s).toFixed(2)).join(", ");
const uptimeLine = (c: Context) => ` ${stamp(now()).slice(-8)} up ${duration(now() - c.host.facts.bootedAt)},  1 user,  load average: ${loads(c)}\n`;

const top: Command = {
    help: "show the busiest processes, once",
    run(c) {
        const { facts } = c.host;
        const [total, used] = [facts.memory, c.host.memoryUsed()];
        const mib = (bytes: number) => (bytes / KB / KB).toFixed(1);
        const all = processes(c).sort((a, b) => b.cpu - a.cpu);
        const busy = c.host.cpuPercent();
        c.out(`top -${uptimeLine(c)}Tasks: ${all.length} total, ${all.filter((p) => p.cpu > 50).length || 1} running\n`);
        c.out(`%Cpu(s): ${(busy * 0.8).toFixed(1)} us, ${(busy * 0.2).toFixed(1)} sy, ${(100 - busy).toFixed(1)} id\nMiB Mem : ${mib(total)} total, ${mib((total - used) * 0.4)} free, ${mib(used)} used, ${mib((total - used) * 0.6)} buff/cache\n\n`);
        const rows = all.slice(0, 20).map((p) => {
            const { percent, time } = cpuOf(c, p);
            return [String(p.pid), p.user.slice(0, 8), human(p.memory).toLowerCase(), percent, memory(c, p), time, p.name];
        });
        c.out(columns([["PID", "USER", "RES", "%CPU", "%MEM", "TIME+", "COMMAND"], ...rows], [0, 2, 3, 4, 5]));
    },
};

const free: Command = {
    help: "show the memory (-h)",
    run(c) {
        const { has } = options(c.args, "h m g k human");
        const { memory: total } = c.host.facts;
        const used = c.host.memoryUsed();
        const idle = (total - used) * 0.4;
        const show = (bytes: number) => (has("h", "human") ? `${human(bytes)}i`.replace(/^(\d+)i$/, "$1B") : String(Math.round(bytes / (has("m") ? KB * KB : has("g") ? KB ** 3 : KB))));
        c.out(columns([["", "total", "used", "free", "shared", "buff/cache", "available"], ["Mem:", ...[total, used, idle, 2.1e6, total - used - idle, total - used].map(show)], ["Swap:", ...[0, 0, 0].map(show), "", "", ""]], [1, 2, 3, 4, 5, 6]).replace(/ +$/gm, ""));
    },
};

const uname: Command = {
    help: "name the system (-a, -r)",
    run(c) {
        const { has } = options(c.args, "a r s n m");
        const { system, name } = c.host.facts;
        const machine = system.arch === "arm64" ? "aarch64" : "x86_64";
        if (has("a")) return c.out(`Linux ${name} ${system.kernel} #1 SMP PREEMPT_DYNAMIC ${machine} GNU/Linux\n`);
        const parts = [has("s") && "Linux", has("n") && name, has("r") && system.kernel, has("m") && machine].filter(Boolean);
        c.out(`${parts.join(" ") || "Linux"}\n`);
    },
};

const id: Command = {
    help: "say who you are, or another user is",
    run(c) {
        const user = c.args[0] ?? c.env.get("USER")!;
        const uid = UIDS[user];
        if (uid === undefined) throw new Failure(`'${user}': no such user`);
        const { groups, gid } = usersOf(c.host).find((u) => u.username === user) ?? { groups: [user], gid: uid };
        const known = new Map(groupsOf(c.host).map((g) => [g.name, g.gid]));
        const named = groups.map((g) => `${known.get(g) ?? uid}(${g})`);
        c.out(`uid=${uid}(${user}) gid=${gid}(${groups[0] ?? user}) groups=${named.join(",")}\n`);
    },
};

function end(c: Context, pid: number) {
    if (pid === Number(c.env.get("$"))) return c.exit();
    if (pid === c.host.service("platypus-agent")?.pid) throw new Failure(`(${pid}) - the demo needs its agent`);
    if (!c.host.processes().some((p) => p.pid === pid)) throw new Failure(`(${pid}) - No such process`);
    if (!c.host.kill(pid)) throw new Failure(`(${pid}) - Operation not permitted`);
}

const kill: Command = {
    help: "end a process by its number",
    run(c) {
        const pids = c.args.filter((a) => !a.startsWith("-"));
        if (pids.length === 0) throw new Failure("usage: kill PID...", 2);
        return each(c, pids, (pid) => {
            if (!/^\d+$/.test(pid)) throw new Failure(`${pid}: arguments must be process IDs`);
            end(c, Number(pid));
        });
    },
};

const named = (c: Context) => {
    const { has, rest } = options(c.args, "f l a x 9");
    return c.host.processes().filter((p) => (has("f") ? p.command : p.name).includes(rest[0] ?? "\0"));
};

const lsblk: Command = {
    help: "list the block devices",
    run(c) {
        const rows = c.files.disks.flatMap((d) => {
            const disk = d.device.replace(/^\/dev\/|\d+$/g, "");
            return [[disk, human(d.total), "disk", ""], [`└─${disk}1`, human(d.total), "part", d.mountpoint]];
        });
        c.out(columns([["NAME", "SIZE", "TYPE", "MOUNTPOINTS"], ...rows], [1]));
    },
};

export const systemCommands: Commands = {
    ps, top, htop: { ...top, help: "as top" }, free, uname, id, kill, lsblk,
    uptime: { help: "say how long the host runs, and its load", run: (c) => c.out(uptimeLine(c)) },
    whoami: { help: "say who you are", run: (c) => c.out(`${c.env.get("USER")}\n`) },
    hostname: { help: "say the name of the host (-I its address)", run: (c) => c.out(`${c.args[0] === "-I" ? c.host.facts.ip : c.host.facts.name}\n`) },
    nproc: { help: "say how many processors there are", run: (c) => c.out(`${c.host.facts.cores}\n`) },
    date: { help: "say the time", run: (c) => c.out(c.args[0] === "+%F" ? `${new Date().toISOString().slice(0, 10)}\n` : `${new Date().toUTCString().replace(",", "").replace("GMT", "UTC")}\n`) },
    mount: { help: "list what is mounted", run: (c) => c.out(c.files.disks.map((d) => `${d.device} on ${d.mountpoint} type ${d.fstype} (rw,relatime)\n`).join("")) },
    pgrep: {
        help: "find processes by name (-f in the whole command)",
        run(c) {
            const found = named(c);
            c.out(found.map((p) => `${p.pid}\n`).join(""));
            return found.length > 0 ? 0 : 1;
        },
    },
    pkill: {
        help: "end processes by name",
        run(c) {
            const found = named(c);
            return found.length === 0 ? 1 : each(c, found.map((p) => String(p.pid)), (pid) => end(c, Number(pid)));
        },
    },
};
