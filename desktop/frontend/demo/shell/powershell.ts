// A small PowerShell for the Windows hosts: the cmdlets that one needs to look around, with
// | between them. What passes is a list of objects, as there; a table is made at the end.

import { FileError, resolvePath } from "../world/files";
import type { Host } from "../world/host";
import { catchUp } from "../world/live";
import { inside, outside } from "../world/paths";
import { now } from "../world/time";
import { CMDLETS, type Row, Trouble } from "./cmdlets";
import { padding, pause, width } from "./command";
import type { Completion } from "./complete";
import type { Screen } from "./shell";

/** What people type in place of the long names. */
const ALIASES: Record<string, string> = {
    cat: "Get-Content", cd: "Set-Location", clear: "Clear-Host", cls: "Clear-Host", del: "Remove-Item", dir: "Get-ChildItem", gc: "Get-Content", gci: "Get-ChildItem", gps: "Get-Process", gsv: "Get-Service", help: "Get-Help", ls: "Get-ChildItem", man: "Get-Help", mkdir: "New-Item", ps: "Get-Process", pwd: "Get-Location",
    rm: "Remove-Item", sasv: "Start-Service", select: "Select-Object", sleep: "Start-Sleep", sls: "Select-String", sort: "Sort-Object", spsv: "Stop-Service", type: "Get-Content", where: "Where-Object", "?": "Where-Object", ft: "Format-Table", echo: "Write-Output",
};

/** The words of one command, without their quotes. */
const wordsOf = (text: string) => [...text.matchAll(/"([^"]*)"|'([^']*)'|(\S+)/g)].map(([, a, b, c]) => a ?? b ?? c ?? "");

/** At the signs outside of quotes. */
function split(line: string, sign: "|" | ";"): string[] {
    const parts = [""];
    let quote = "";
    for (const char of line) {
        if (quote ? char === quote : `"'`.includes(char)) quote = quote ? "" : char;
        if (char === sign && !quote) parts.push("");
        else parts[parts.length - 1] += char;
    }
    return parts.map((p) => p.trim()).filter(Boolean);
}

export interface Arguments {
    /** What has no name before it. */
    rest: string[];
    /** By the name in lower case; a switch is "". */
    named: Map<string, string>;
}

function argumentsOf(words: string[]): Arguments {
    const [rest, named] = [[] as string[], new Map<string, string>()];
    for (let i = 0; i < words.length; i++) {
        const name = /^-([A-Za-z]\w*)$/.exec(words[i]!)?.[1]?.toLowerCase();
        if (!name) rest.push(words[i]!);
        else named.set(name, words[i + 1] && !/^-[A-Za-z]/.test(words[i + 1]!) ? words[++i]! : "");
    }
    return { rest, named };
}

export class PowerShell {
    cwd = inside("C:\\Windows\\System32");
    readonly history: string[] = [];
    readonly env = new Map([["?", "0"]]);
    ended = false;
    private readonly process: { pid: number; close: () => void };

    constructor(
        readonly host: Host,
        readonly screen: Screen,
    ) {
        this.process = host.openShell("SYSTEM");
        this.env.set("$", String(this.process.pid));
    }

    get prompt(): string {
        return this.host.kind.prompt("", shown(this.cwd));
    }

    end() {
        this.ended = true;
        this.process.close();
    }

    path = (text: string) => (/^[A-Za-z]:/.test(text) ? resolvePath(inside(text)) : resolvePath(text.replaceAll("\\", "/").replace(/^\//, "/C:/"), this.cwd));

    async run(line: string, signal: AbortSignal): Promise<number> {
        catchUp([this.host], now());
        let code = 0;
        for (const command of split(line, ";")) {
            if (this.ended || signal.aborted) break;
            code = await this.pipeline(split(command, "|"), signal);
        }
        this.env.set("?", String(code));
        return code;
    }

    private async pipeline(commands: string[], signal: AbortSignal): Promise<number> {
        let rows: Row[] | string = [];
        for (const text of commands) {
            const [typed = "", ...words] = wordsOf(text);
            const name = ALIASES[typed.toLowerCase()] ?? typed;
            const cmdlet = Object.entries(CMDLETS).find(([known]) => known.toLowerCase() === name.toLowerCase().replace(/\.exe$/, ""))?.[1];
            try {
                if (!cmdlet) throw new Trouble(`The term '${typed}' is not recognized as the name of a cmdlet. In the demo there are those that "help" lists.`);
                rows = (await cmdlet.run({ shell: this, host: this.host, input: rows, signal, pause: (s) => pause(s * 1000, signal), ...argumentsOf(words), words })) ?? [];
            } catch (e) {
                if (!(e instanceof Trouble || e instanceof FileError)) throw e;
                const message = e instanceof FileError ? (e.code === "ENOENT" ? `Cannot find path '${shown(e.path)}' because it does not exist.` : `${shown(e.path)}: ${e.message}`) : e.message;
                this.screen.write(this.screen.columns > 0 ? `\x1b[31m${name} : ${message}\x1b[0m\n` : `${name} : ${message}\n`);
                return 1;
            }
        }
        this.screen.write(typeof rows === "string" ? rows : table(rows));
        return 0;
    }

    complete(line: string): Completion {
        const start = /[^\s|;]*$/.exec(line)!.index;
        const word = line.slice(start);
        if (/(^|[|;])\s*$/.test(line.slice(0, start))) return { start, choices: Object.keys(CMDLETS).filter((n) => n.toLowerCase().startsWith(word.toLowerCase())).map((n) => `${n} `).sort() };
        const cut = word.lastIndexOf("\\") + 1;
        const dir = this.host.files.find(this.path(word.slice(0, cut) || "."));
        const entries = dir?.kind === "dir" ? [...dir.entries.keys()] : [];
        return { start, choices: entries.filter((n) => n.toLowerCase().startsWith(word.slice(cut).toLowerCase())).map((n) => word.slice(0, cut) + n).sort() };
    }
}

/** The root of a drive has a "\" at its end. */
export const shown = (path: string) => outside(path).replace(/^([A-Z]:)$/, "$1\\");

/** The columns of what comes out; a name with "_" before it is for filters only. */
function table(rows: Row[]): string {
    if (rows.length === 0) return "";
    const names = Object.keys(rows[0]!).filter((n) => !n.startsWith("_"));
    const right = names.map((n) => typeof rows[0]![n] === "number");
    const cell = (value: Row[string] | undefined) => String(value ?? "");
    const widths = names.map((n) => Math.max(n.length, ...rows.map((r) => width(cell(r[n])))));
    const row = (cells: string[]) => `${cells.map((c, i) => (right[i] ? padding(c, widths[i]!) + c : c + padding(c, widths[i]!))).join(" ").trimEnd()}\n`;
    return `\n${row(names)}${row(names.map((n) => "-".repeat(n.length)))}${rows.map((r) => row(names.map((n) => cell(r[n])))).join("")}\n`;
}

