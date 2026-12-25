import { type Command, type Commands, type Context, Failure, columns, pause } from "./command";
import { commandOf, namesOn } from "./commands";

const echo: Command = {
    help: "show a text",
    run(c) {
        const [first] = c.args;
        const flags = first && /^-[ne]+$/.test(first) ? first : "";
        const text = c.args.slice(flags ? 1 : 0).join(" ");
        const escapes: Record<string, string> = { n: "\n", t: "\t", "\\": "\\" };
        c.out((flags.includes("e") ? text.replace(/\\([nt\\])/g, (_, e: string) => escapes[e]!) : text) + (flags.includes("n") ? "" : "\n"));
    },
};

const isThere = (c: Context, name: string) => !!commandOf(c.host, name) && (name !== "docker" || c.host.containers.length > 0);

const help: Command = {
    help: "list what there is",
    run(c) {
        const names = namesOn(c.host).filter((n) => isThere(c, n)).sort();
        c.out("This is a small shell on made-up data. It has pipes, > >> <, && || ;, *, $VAR, Tab and the history.\n\n");
        c.out(columns(names.map((n) => [`  ${n}`, commandOf(c.host, n)!.help])));
        if (c.host.linux) c.out("\nTo begin with: df -h, then du -h -d 1 on the disk that is full.\n");
    },
};

const which: Command = {
    help: "say where a command is",
    run(c) {
        const found = c.args.filter((n) => isThere(c, n));
        c.out(found.map((n) => `/usr/bin/${n}\n`).join(""));
        return found.length === c.args.length ? 0 : 1;
    },
};

const sleep: Command = {
    help: "wait for seconds",
    async run(c) {
        const seconds = Number(c.args[0]?.replace(/s$/, ""));
        if (!(seconds >= 0)) throw new Failure(`invalid time interval '${c.args[0] ?? ""}'`);
        return (await pause(seconds * 1000, c.signal)) ? 130 : 0;
    },
};

const setVariable: Command = {
    help: "set a variable, as in export NAME=text",
    run(c) {
        for (const arg of c.args) {
            const [, name, value] = /^(\w+)=(.*)$/s.exec(arg) ?? [];
            if (name) c.env.set(name, value!);
        }
    },
};

const absent = (help: string, message: string): Command => ({
    help,
    run: () => {
        throw new Failure(message);
    },
});

const editor = absent("no editor: use echo TEXT > FILE, or the editor of the page Files", "no editor in the demo. Use echo TEXT > FILE, or the editor of the page Files.");
const power = absent("not part of the demo", "not part of the demo: it has no console to start the host again.");

export const miscCommands: Commands = {
    echo, help, which, sleep, export: setVariable, vi: editor, vim: editor, nano: editor, reboot: power, shutdown: power,
    env: { help: "list the variables", run: (c) => c.out([...c.env].filter(([k]) => /^\w{2,}$/.test(k)).map(([k, v]) => `${k}=${v}\n`).join("")) },
    history: { help: "list what you entered", run: (c) => c.out(c.history.map((l, i) => `${String(i + 1).padStart(5)}  ${l}\n`).join("")) },
    clear: { help: "empty the screen (Ctrl+L)", run: (c) => c.out("\x1b[H\x1b[2J\x1b[3J") },
    exit: { help: "end the shell (Ctrl+D)", run: (c) => c.exit() },
    sudo: { help: "run a command as root, which you are", run: (c) => (c.args.length > 0 ? c.run(c.args.filter((a, i) => i > 0 || a !== "-i")) : undefined) },
    man: { help: "say what a command does", run: (c) => c.out(`${c.args[0] ?? "man"} - ${commandOf(c.host, c.args[0] ?? "man")?.help ?? "nothing known"}\n`) },
    true: { help: "work", run: () => 0 },
    false: { help: "fail", run: () => 1 },
};
