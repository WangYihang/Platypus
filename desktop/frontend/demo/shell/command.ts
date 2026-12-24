import type { Host } from "../world/host";
import type { Surroundings } from "./expand";

/** What a command gets, and where its output goes. */
export interface Context extends Surroundings {
    host: Host;
    /** As it was called, and what follows. */
    name: string;
    args: string[];
    /** What came through a pipe or from a file. */
    input?: string;
    out: (text: string) => void;
    err: (text: string) => void;
    /** Ctrl+C. */
    signal: AbortSignal;
    columns: number;
    history: readonly string[];
    cd: (path: string) => void;
    exit: () => void;
    /** Runs another command in place of this one, as sudo does. */
    run: (args: string[]) => Promise<number>;
}

/** The exit code; without one it worked. */
type Result = number | void;

export interface Command {
    /** One line for help. */
    help: string;
    run: (c: Context) => Result | Promise<Result>;
}
export type Commands = Record<string, Command>;

/** A command that ends with a message, and mostly with the code 1. */
export class Failure extends Error {
    constructor(
        message: string,
        readonly code = 1,
    ) {
        super(message);
    }
}

export interface Options {
    has: (...names: string[]) => boolean;
    value: (...names: string[]) => string | undefined;
    rest: string[];
}

/**
 * Reads options as commands do: -lh, -n 5, -n5, --lines=5. known are the letters and long
 * names; one with ":" behind it has a value.
 */
export function options(args: readonly string[], known: string): Options {
    const names = new Map(known.split(" ").map((k) => [k.replace(":", ""), k.endsWith(":")]));
    const found = new Map<string, string>();
    const rest: string[] = [];
    const queue = [...args];
    const take = (name: string, shown: string, attached?: string) => {
        const withValue = names.get(name);
        if (withValue === undefined) throw new Failure(`${shown.startsWith("--") ? "unrecognized option" : "invalid option --"} '${shown.startsWith("--") ? shown : name}'`, 2);
        const value = withValue ? (attached ?? queue.shift()) : "";
        if (value === undefined) throw new Failure(`option requires an argument -- '${name}'`, 2);
        found.set(name, value);
        return withValue;
    };
    while (queue.length > 0) {
        const arg = queue.shift()!;
        if (arg === "--") {
            rest.push(...queue);
            break;
        }
        const long = /^--([^=]+)(?:=(.*))?$/.exec(arg);
        if (long) take(long[1]!, arg, long[2]);
        else if (!/^-./.test(arg)) rest.push(arg);
        else for (let i = 1; i < arg.length && !take(arg[i]!, arg, arg.slice(i + 1) || undefined); i++);
    }
    return { has: (...n) => n.some((name) => found.has(name)), value: (...n) => n.map((name) => found.get(name)).find((v) => v !== undefined), rest };
}

/** Chinese characters take two places in a terminal. */
export const width = (text: string) => text.length + (text.match(/[\u2e80-\uffef]/g)?.length ?? 0);
export const padding = (text: string, to: number) => " ".repeat(Math.max(0, to - width(text)));

/** Lines of columns: those named in right are aligned to the right. */
export function columns(rows: string[][], right: readonly number[] = []): string {
    const widths = (rows[0] ?? []).map((_, i) => Math.max(...rows.map((r) => width(r[i] ?? ""))));
    const cell = (text: string, i: number, last: boolean) => (right.includes(i) ? padding(text, widths[i]!) + text : last ? text : text + padding(text, widths[i]!));
    return rows.map((r) => `${r.map((text, i) => cell(text, i, i === r.length - 1)).join(" ")}\n`).join("");
}

/** A size as ls -h, du -h and df -h write it: rounded up, one digit below 10. */
export function human(bytes: number): string {
    const units = ["", "K", "M", "G", "T"];
    let unit = 0;
    while (bytes >= 1024 && unit < units.length - 1) {
        bytes /= 1024;
        unit++;
    }
    const shown = unit > 0 && bytes < 10 ? (Math.ceil(bytes * 10 - 1e-9) / 10).toFixed(1) : String(Math.ceil(bytes - 1e-9));
    return shown + units[unit];
}

/** Waits, and says whether Ctrl+C ended it. In a hidden tab it goes on waiting. */
export function pause(ms: number, signal: AbortSignal): Promise<boolean> {
    return new Promise((resolve) => {
        if (signal.aborted) return resolve(true);
        const over = () => {
            if (globalThis.document?.hidden) timer = setTimeout(over, ms);
            else end(false);
        };
        let timer = setTimeout(over, ms);
        const stop = () => end(true);
        const end = (stopped: boolean) => {
            clearTimeout(timer);
            signal.removeEventListener("abort", stop);
            resolve(stopped);
        };
        signal.addEventListener("abort", stop, { once: true });
    });
}

/** Runs one step for each argument; one that fails is said, and the others still run. */
export function each(c: Context, items: readonly string[], step: (item: string) => void): number {
    let code = 0;
    for (const item of items) {
        try {
            step(item);
        } catch (e) {
            if (!(e instanceof Failure)) throw e;
            c.err(`${c.name}: ${e.message}\n`);
            code = e.code;
        }
    }
    return code;
}
