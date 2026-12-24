import { listeners } from "../api/listeners";
import { type Node, nameOf, textOf } from "../world/files";
import type { Host, Service } from "../world/host";
import { PASSWORD, SMB1, hotfixes, pendingOn, tasksOf, users } from "../world/systems/windows";
import { GB, MB, now } from "../world/time";
import { networkOf } from "../world/address";
import { ahead } from "../world/clock";
import { world } from "../world/current";
import type { Arguments, PowerShell } from "./powershell";

export type Row = Record<string, string | number>;

interface Call extends Arguments {
    shell: PowerShell;
    host: Host;
    /** What came through a pipe. */
    input: Row[] | string;
    words: string[];
    signal: AbortSignal;
    pause: (seconds: number) => Promise<boolean>;
}

interface Cmdlet {
    help: string;
    run: (c: Call) => Row[] | string | void | Promise<Row[] | string | void>;
}

/** What went wrong, as the red text says it. */
export class Trouble extends Error {}

const like = (pattern: string) => new RegExp(`^${pattern.replace(/[.+^${}()|[\]\\]/g, "\\$&").replaceAll("*", ".*").replaceAll("?", ".")}$`, "i");
const dated = (host: Host, unix: number) => {
    const at = new Date((unix + ahead(host.facts.place.timezone)) * 1000);
    return world.windows.date(at.getUTCFullYear(), at.getUTCMonth() + 1, at.getUTCDate(), at.getUTCHours(), String(at.getUTCMinutes()).padStart(2, "0"));
};
const asked = ({ rest, named }: Call, ...names: string[]) => names.map((n) => named.get(n)).find(Boolean) ?? rest[0];

const serviceRow = (s: Service): Row => ({ Status: s.state === "active" ? "Running" : "Stopped", Name: s.name, DisplayName: s.description, _StartType: { automatic: "Automatic", manual: "Manual", disabled: "Disabled" }[s.starts ?? "automatic"] });

function servicesOf(c: Call): Service[] {
    const names = typeof c.input !== "string" && c.input.length > 0 ? c.input.map((r) => String(r.Name)) : [asked(c, "name") ?? "*"];
    return names.flatMap((name) => {
        const all = c.host.services.filter((s) => like(name).test(s.name) || like(name).test(s.description));
        if (all.length === 0 && !name.includes("*")) throw new Trouble(`Cannot find any service with service name '${name}'.`);
        return all;
    }).sort((a, b) => (a.name.toLowerCase() < b.name.toLowerCase() ? -1 : 1));
}

const change = (help: string, step: (host: Host, s: Service) => void): Cmdlet => ({
    help,
    run(c) {
        if (!asked(c, "name") && c.input.length === 0) throw new Trouble("Supply the name of a service.");
        for (const s of servicesOf(c)) {
            if (s.name === c.host.kind.agent) throw new Trouble("The demo needs its agent: this terminal runs in it.");
            if (s.starts === "disabled") throw new Trouble(`Service '${s.description} (${s.name})' cannot be started because it is disabled.`);
            step(c.host, s);
        }
    },
});

const entryRow = (host: Host, name: string, node: Node): Row => ({ Mode: node.kind === "dir" ? "d-----" : "-a----", LastWriteTime: dated(host, node.mtime), Length: node.kind === "dir" ? "" : node.size, Name: name });

const OPERATORS: Record<string, (value: string | number, to: string) => boolean> = {
    eq: (a, b) => String(a).toLowerCase() === b.toLowerCase(), ne: (a, b) => String(a).toLowerCase() !== b.toLowerCase(), like: (a, b) => like(b).test(String(a)), match: (a, b) => new RegExp(b, "i").test(String(a)),
    gt: (a, b) => Number(a) > sized(b), lt: (a, b) => Number(a) < sized(b),
};
const sized = (text: string) => parseFloat(text) * ({ KB: 1024, MB, GB }[/[KMG]B$/i.exec(text)?.[0].toUpperCase() ?? ""] ?? 1);
/** A column by its name, also one that the table does not show, or shows with its unit: CPU is CPU(s). */
const valueOf = (row: Row, name = "") => Object.entries(row).find(([k]) => k.replace(/^_|\(.*$/g, "").toLowerCase() === name.replace(/\(.*$/, "").toLowerCase())?.[1] ?? "";
const rowsOf = (input: Call["input"]): Row[] => (typeof input === "string" ? input.split("\n").filter(Boolean).map((Line) => ({ Line })) : input);

const smb = (h: Host): Row[] => [{ EnableSMB1Protocol: h.settings.get(SMB1)!, EnableSMB2Protocol: "True", RequireSecuritySignature: "False" }];

const LOGON = ["AutoAdminLogon", "DefaultUserName", PASSWORD];

export const CMDLETS: Record<string, Cmdlet> = {
    "Get-Service": { help: "list the services (-Name)", run: (c) => servicesOf(c).map(serviceRow) },
    "Start-Service": change("start a service", (h, s) => void h.start(s)),
    "Stop-Service": change("stop a service", (h, s) => h.stop(s)),
    "Restart-Service": change("stop a service and start it again", (h, s) => {
        h.stop(s);
        h.start(s);
    }),
    "Get-Process": {
        help: "list the processes (-Name)",
        run: (c) => c.host.processes().filter((p) => like(asked(c, "name") ?? "*").test(p.name.replace(/\.exe$/, ""))).map((p) => ({ "WS(M)": Math.round(p.memory / MB), "CPU(s)": Number((((now() - p.started) * p.cpu) / 100).toFixed(1)), Id: p.pid, ProcessName: p.name.replace(/\.exe$/, "") })).sort((a, b) => (a.ProcessName < b.ProcessName ? -1 : 1)),
    },
    "Stop-Process": {
        help: "end a process (-Id)",
        run(c) {
            const id = Number(asked(c, "id"));
            if (id === c.host.agentPid) throw new Trouble("The demo needs its agent: this terminal runs in it.");
            if (!c.host.kill(id)) throw new Trouble(`Cannot stop the process with the Id ${id || ""}: Access is denied.`);
        },
    },
    "Get-ChildItem": {
        help: "list a folder (-Recurse)",
        run(c) {
            const path = c.shell.path(asked(c, "path") ?? ".");
            const node = c.host.files.get(path);
            if (node.kind === "file") return [entryRow(c.host, nameOf(path), node)];
            if (c.named.has("recurse")) return [...c.host.files.walk(path)].slice(1).map(([at, n]) => entryRow(c.host, at.slice(path.length + 1).replaceAll("/", "\\"), n));
            return [...node.entries].map(([name, n]) => entryRow(c.host, name, n)).sort((a, b) => Number(a.Mode === "-a----") - Number(b.Mode === "-a----") || (String(a.Name).toLowerCase() < String(b.Name).toLowerCase() ? -1 : 1));
        },
    },
    "Set-Location": {
        help: "go to a folder",
        run(c) {
            const path = c.shell.path(asked(c, "path") ?? "C:\\");
            c.host.files.dir(path);
            c.shell.cwd = path;
        },
    },
    "Get-Location": { help: "say in which folder you are", run: (c) => [{ Path: c.shell.prompt.slice(3, -2) }] },
    "Get-Content": {
        help: "show a file (-Tail)",
        run(c) {
            const file = c.host.files.file(c.shell.path(asked(c, "path") ?? ""));
            if (!file.data) throw new Trouble("The demo has only the size of this file, not its content.");
            const lines = textOf(file).replaceAll("\r\n", "\n").replace(/\n$/, "").split("\n");
            return `${lines.slice(-(Number(c.named.get("tail")) || lines.length)).join("\n")}\n`;
        },
    },
    "New-Item": { help: "make a folder", run: (c) => c.host.files.mkdir(c.shell.path(asked(c, "path") ?? ""), { parents: true, owner: "SYSTEM" }) },
    "Remove-Item": { help: "delete a file or a folder (-Recurse)", run: (c) => c.host.files.remove(c.shell.path(asked(c, "path") ?? ""), { recursive: c.named.has("recurse") }) },
    "Get-Volume": {
        help: "show the room on the disks",
        run: ({ host }) => host.files.disks.map((d) => ({ DriveLetter: d.device.slice(0, 1), FileSystemType: d.fstype, HealthStatus: "Healthy", SizeRemaining: `${(host.files.free(d) / GB).toFixed(2)} GB`, Size: `${(d.total / GB).toFixed(2)} GB` })),
    },
    "Measure-Object": { help: "count what comes (-Sum Length)", run: (c) => [{ Count: rowsOf(c.input).length, ...(c.named.has("sum") && { Sum: rowsOf(c.input).reduce((sum, r) => sum + (Number(valueOf(r, c.named.get("sum") || c.rest[0])) || 0), 0) }) }] },
    "Get-WinEvent": {
        help: "show the event log, the newest first (-MaxEvents)",
        run: (c) => c.host.journal.slice(-(Number(c.named.get("maxevents")) || 20)).reverse().map((l) => ({ TimeCreated: dated(c.host, l.at), LevelDisplayName: world.windows.levels[l.priority <= 3 ? 0 : l.priority === 4 ? 1 : 2], ProviderName: l.unit, Message: l.message.slice(0, 90) })),
    },
    "Get-HotFix": { help: "list the updates that are installed", run: ({ host }) => hotfixes(host).map(([HotFixID, Description]) => ({ Source: host.facts.name.toUpperCase(), Description, HotFixID, InstalledBy: "NT AUTHORITY\\SYSTEM" })) },
    "Get-WindowsUpdate": { help: "list the updates that wait", run: ({ host }) => [pendingOn(host)].flatMap((p) => (p ? [{ KB: p.kb, Title: p.title }] : [])) },
    "Get-ScheduledTask": { help: "list the scheduled tasks", run: (c) => tasksOf(c.host).filter((t) => like(asked(c, "taskname") ?? "*").test(t.name)).map((t) => ({ TaskPath: t.path, TaskName: t.name, State: t.disabled ? "Disabled" : "Ready" })) },
    "Get-LocalUser": { help: "list the accounts", run: ({ host }) => users(host).users.map((u) => ({ Name: u.username, Enabled: u.isLocked ? "False" : "True", FullName: "fullName" in u ? (u.fullName ?? "") : "" })) },
    "Get-NetTCPConnection": { help: "list the ports that wait", run: ({ host }) => listeners(host).map((l) => ({ LocalAddress: l.address, LocalPort: l.port, State: "Listen", OwningProcess: l.owners[0]!.pid })) },
    "Get-SmbServerConfiguration": { help: "show the settings of the file sharing", run: ({ host }) => smb(host) },
    "Set-SmbServerConfiguration": {
        help: "change them: -EnableSMB1Protocol $false",
        run({ host, named }) {
            const value = named.get(SMB1.toLowerCase());
            if (!value || !/^\$(true|false)$/i.test(value)) throw new Trouble("In the demo only -EnableSMB1Protocol $true or $false can be set.");
            host.settings.set(SMB1, value.toLowerCase() === "$true" ? "True" : "False");
        },
    },
    "Get-ItemProperty": { help: "show the automatic logon: Get-ItemProperty \"HKLM:\\SOFTWARE\\Microsoft\\Windows NT\\CurrentVersion\\Winlogon\"", run: ({ host }) => LOGON.filter((n) => host.settings.has(n)).map((Name) => ({ Name, Value: host.settings.get(Name)! })) },
    "Remove-ItemProperty": {
        help: "delete a value of it (-Name DefaultPassword)",
        run({ host, named }) {
            const name = LOGON.find((n) => n.toLowerCase() === named.get("name")?.toLowerCase());
            if (!name) throw new Trouble("In the demo only the values of the automatic logon are there.");
            host.settings.delete(name);
        },
    },
    "Where-Object": {
        help: "keep some: Where-Object Status -eq Running",
        run(c) {
            const [name = "", operator = "", ...to] = c.words.filter((w) => w !== "{" && w !== "}").map((w) => w.replace(/^\{?\$_\./, "").replace(/\}$/, ""));
            const test = OPERATORS[operator.replace(/^-/, "").toLowerCase()];
            if (!test) throw new Trouble("In the demo it takes one comparison, such as: Status -eq Running");
            return rowsOf(c.input).filter((r) => test(valueOf(r, name), to.join(" ")));
        },
    },
    "Sort-Object": {
        help: "sort by a column (-Descending)",
        run(c) {
            const name = asked(c, "property", "descending");
            const down = c.named.has("descending") ? -1 : 1;
            return [...rowsOf(c.input)].sort((a, b) => (valueOf(a, name) < valueOf(b, name) ? -down : down));
        },
    },
    "Select-Object": {
        help: "take the first ones or some columns (-First 5, Name,Id)",
        run(c) {
            const rows = rowsOf(c.input).slice(0, Number(c.named.get("first")) || undefined);
            const names = c.rest.flatMap((r) => r.split(",")).filter(Boolean);
            return names.length === 0 ? rows : rows.map((r) => Object.fromEntries(names.map((n) => [n, valueOf(r, n)])));
        },
    },
    "Select-String": {
        help: "keep lines with a text",
        run: (c) => rowsOf(c.input).filter((r) => Object.values(r).join(" ").toLowerCase().includes((asked(c, "pattern") ?? "").toLowerCase())),
    },
    "Format-Table": { help: "as a table, which it is anyway", run: (c) => c.input },
    "Get-Date": { help: "say the time", run: ({ host }) => `${dated(host, now())}\n` },
    "Write-Output": { help: "show a text", run: ({ words }) => `${words.join(" ")}\n` },
    "Start-Sleep": { help: "wait for seconds", run: async (c) => {
            await c.pause(Number(asked(c, "seconds")) || 0);
        } },
    hostname: { help: "say the name of the host", run: ({ host }) => `${host.facts.name}\n` },
    whoami: { help: "say who you are", run: () => "nt authority\\system\n" },
    ipconfig: {
        help: "show the network",
        run: ({ host: { facts: { ip } } }) => world.windows.ipconfig(ip, `${networkOf(ip)}.1`),
    },
    "Get-Help": { help: "list what there is", run: () => `This is a small PowerShell on made-up data. It has pipes, ; and Tab.\n${Object.entries(CMDLETS).map(([name, { help }]) => `  ${name.padEnd(27)} ${help}\n`).join("")}` },
    "Clear-Host": { help: "empty the screen", run: () => "\x1b[H\x1b[2J\x1b[3J" },
    exit: { help: "end the shell", run: ({ shell }) => shell.end() },
};
