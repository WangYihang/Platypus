import { resolvePath } from "../world/files";
import { namesOn } from "./commands";
import type { Shell } from "./shell";

export interface Completion {
    /** What the word that is being typed can become. */
    choices: string[];
    /** Where that word begins. */
    start: number;
}

const NAMED: Record<string, (s: Shell) => string[]> = {
    systemctl: ({ host }) => ["cat", "is-active", "list-timers", "list-units", "reset-failed", "restart", "start", "status", "stop", ...host.services.map((s) => s.name)],
    docker: ({ host }) => ["compose", "images", "ps", "restart", "start", "stop", ...host.containers.map((c) => c.name)],
    journalctl: ({ host }) => host.services.map((s) => s.name),
};

const quoted = (name: string) => name.replace(/[ '"\\$&;|<>()*?]/g, "\\$&");

function paths(shell: Shell, word: string, onlyDirectories: boolean): string[] {
    const cut = word.lastIndexOf("/") + 1;
    const [dir, begin] = [word.slice(0, cut), word.slice(cut)];
    const node = shell.host.files.find(resolvePath(dir.replace(/^~(?=\/)/, shell.host.kind.home("root")) || ".", shell.cwd));
    if (node?.kind !== "dir") return [];
    return [...node.entries]
        .filter(([name, n]) => name.startsWith(begin) && (begin || !name.startsWith(".")) && (!onlyDirectories || n.kind === "dir"))
        .map(([name, n]) => dir + quoted(name) + (n.kind === "dir" ? "/" : " "))
        .sort();
}

/** What the end of a line can become with Tab. */
export function complete(shell: Shell, line: string): Completion {
    const start = /(?:[^\s|;&<>\\]|\\.)*$/.exec(line)!.index;
    const word = line.slice(start).replace(/\\(.)/g, "$1");
    const before = (line.slice(0, start).split(/[|;&]/).at(-1) ?? "").trim().replace(/^sudo\b\s*/, "");
    const from = (names: string[]) => names.filter((n) => n.startsWith(word)).map((n) => `${n} `).sort();
    if (before === "" && !word.includes("/")) return { start, choices: from(namesOn(shell.host)) };
    const command = before.split(/\s+/)[0]!;
    const named = NAMED[command];
    return { start, choices: named ? from(named(shell)) : paths(shell, word, command === "cd" || command === "rmdir") };
}
