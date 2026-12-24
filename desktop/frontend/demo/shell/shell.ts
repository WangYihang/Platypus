import { FileError, resolvePath, textOf } from "../world/files";
import { catchUp } from "../world/live";
import { now } from "../world/time";
import type { Host } from "../world/host";
import { type Context, Failure } from "./command";
import { commandOf } from "./commands";
import { expand } from "./expand";
import { type Redirect, type Simple, SyntaxFault, parse } from "./parse";

/** The screen of a shell; without columns it is none, and nothing is colored. */
export interface Screen {
    write: (text: string) => void;
    columns: number;
}

const MISSING = /^(apt|apt-get|awk|dig|gzip|make|perl|python3?|scp|screen|ssh|su|tar|tmux|wget|xargs|yum|crontab|git|dmesg|passwd|useradd|for|while|if)$/;

interface Streams {
    input?: string;
    out: (text: string) => void;
    err: (text: string) => void;
}

/** A shell on a host: what is typed goes in as lines, and what comes out onto the screen. */
export class Shell {
    cwd: string;
    readonly history: string[] = [];
    readonly env: Map<string, string>;
    ended = false;
    private readonly process: { pid: number; close: () => void };

    constructor(
        readonly host: Host,
        readonly screen: Screen,
    ) {
        const home = (this.cwd = host.kind.home("root"));
        this.env = new Map([["HOME", home], ["USER", "root"], ["SHELL", host.kind.shell], ["PATH", "/usr/sbin:/usr/bin"], ["PWD", home], ["LANG", "C.UTF-8"], ["?", "0"]]);
        this.process = host.openShell("root");
        this.env.set("$", String(this.process.pid));
    }

    /** What it calls itself in a message. */
    private get name() {
        return this.host.kind.shell.split("/").pop()!;
    }

    get prompt(): string {
        const home = this.host.kind.home("root");
        const at = this.cwd === home ? "~" : this.cwd.startsWith(`${home}/`) ? `~${this.cwd.slice(home.length)}` : this.cwd;
        return this.host.kind.prompt(this.host.facts.name, at);
    }

    end() {
        this.ended = true;
        this.process.close();
    }

    /** Runs a line to its end and returns the exit code. */
    async run(line: string, signal: AbortSignal): Promise<number> {
        catchUp([this.host], now());
        try {
            for (const { commands: all, after } of parse(line)) {
                const worked = this.env.get("?") === "0";
                if (this.ended || signal.aborted || (after === "&&" && !worked) || (after === "||" && worked)) continue;
                this.env.set("?", String(await this.pipeline(all, signal)));
            }
        } catch (e) {
            if (!(e instanceof SyntaxFault)) throw e;
            this.screen.write(`${this.name}: ${e.message}\n`);
            this.env.set("?", "2");
        }
        return Number(this.env.get("?"));
    }

    private async pipeline(all: Simple[], signal: AbortSignal): Promise<number> {
        let input: string | undefined;
        let code = 0;
        for (const [i, simple] of all.entries()) {
            let output = "";
            const last = i === all.length - 1;
            const out = last ? this.screen.write : (text: string) => void (output += text);
            code = await this.simple(simple, { input, out, err: this.screen.write }, last, signal);
            input = output;
        }
        return code;
    }

    private async simple({ words, redirects }: Simple, streams: Streams, last: boolean, signal: AbortSignal): Promise<number> {
        const [name, ...args] = words.flatMap((w) => expand(w, this.around));
        const files: { path: string; append: boolean; text: string }[] = [];
        try {
            const to = redirects.reduce((s, r) => this.redirect(r, s, files), streams);
            const toScreen = last && to.out === streams.out;
            const code = name === undefined ? 0 : await this.command([name, ...args], to, toScreen ? this.screen.columns : 0, signal);
            for (const { path, append, text } of files) this.host.files.write(path, text, { append });
            return code;
        } catch (e) {
            if (!(e instanceof FileError)) throw e;
            streams.err(`${this.name}: ${e.path}: ${e.message}\n`);
            return 1;
        }
    }

    private get around() {
        return { files: this.host.files, cwd: this.cwd, env: this.env };
    }

    private redirect({ from, append, to }: Redirect, s: Streams, files: { path: string; append: boolean; text: string }[]): Streams {
        if (to === 1 || to === 2) return { ...s, [from === 2 ? "err" : "out"]: to === 1 ? s.out : s.err };
        const path = resolvePath(expand(to, this.around)[0] ?? "", this.cwd);
        if (from === 0) return { ...s, input: textOf(this.host.files.file(path)) };
        const file = { path, append, text: "" };
        if (path !== "/dev/null") {
            // As a shell does it: the file is there and empty before the command runs.
            this.host.files.write(path, "", { append });
            files.push({ ...file, append: true });
        }
        const target = files.at(-1) ?? file;
        const write = (text: string) => void ((path === "/dev/null" ? file : target).text += text);
        return { ...s, [from === 2 ? "err" : "out"]: write };
    }

    private async command([name = "", ...args]: string[], streams: Streams, columns: number, signal: AbortSignal): Promise<number> {
        const assigned = /^(\w+)=(.*)$/s.exec(name);
        if (assigned) {
            this.env.set(assigned[1]!, assigned[2]!);
            return args.length > 0 ? this.command(args, streams, columns, signal) : 0;
        }
        const command = commandOf(this.host, name);
        if (!command) {
            streams.err(MISSING.test(name) ? `${this.name}: ${name}: not part of the demo, see help\n` : `${this.name}: ${name}: command not found\n`);
            return 127;
        }
        const context: Context = {
            ...this.around, ...streams, host: this.host, name, args, signal, columns, history: this.history,
            cd: (path) => {
                this.env.set("OLDPWD", this.cwd);
                this.env.set("PWD", path);
                this.cwd = path;
            },
            exit: () => this.end(),
            run: (all) => this.command(all, streams, columns, signal),
        };
        try {
            return (await command.run(context)) ?? 0;
        } catch (e) {
            if (e instanceof FileError) streams.err(`${name}: ${e.path}: ${e.message}\n`);
            else if (e instanceof Failure) streams.err(e.code === 127 ? `${this.name}: ${name}: ${e.message}\n` : `${name === "systemctl" ? "" : `${name}: `}${e.message}\n`);
            else throw e;
            return e instanceof Failure ? e.code : 1;
        }
    }
}
