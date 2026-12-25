import type { Host } from "../world/host";
import { LineEditor, firstKey } from "./editor";
import { completeIn, openShell } from "./open";
import type { Screen } from "./shell";

const welcome = (host: Host) => `${host.facts.system.name}, ${host.facts.name}\r\nDemo with made-up data. "help" lists the commands.\r\n\r\n`;

/** A shell at a terminal: keys go in, and what the terminal shows comes out. */
export class Session {
    readonly shell: ReturnType<typeof openShell>;
    private readonly screen: Screen;
    private readonly editor: LineEditor;
    /** What was typed while a command ran. */
    private waiting = "";
    private running?: AbortController;

    constructor(
        host: Host,
        columns: number,
        private readonly write: (text: string) => void,
        private readonly onEnd: () => void,
    ) {
        this.screen = { columns, write: (text) => write(text.replace(/\r?\n/g, "\r\n")) };
        this.shell = openShell(host, this.screen);
        this.editor = new LineEditor({ write, columns: () => this.screen.columns }, this.shell.history, (line) => completeIn(this.shell, line));
        write(welcome(host));
        this.editor.start(this.shell.prompt);
    }

    /** Whether a command runs. */
    get busy() {
        return this.running !== undefined;
    }

    resize(columns: number) {
        this.screen.columns = columns;
    }

    close() {
        this.running?.abort();
        this.shell.end();
    }

    input(data: string) {
        this.waiting += data;
        while (this.waiting && !this.shell.ended) {
            if (this.running) {
                // Ctrl+C also takes back what was typed ahead.
                if (!this.waiting.includes("\x03")) return;
                this.waiting = this.waiting.slice(this.waiting.lastIndexOf("\x03") + 1);
                this.running.abort();
                return;
            }
            const key = firstKey(this.waiting);
            this.waiting = this.waiting.slice(key.length);
            this.key(key);
        }
    }

    private key(key: string) {
        if (key === "\r" || key === "\n" || key === "\r\n") {
            void this.enter();
        } else if (key === "\x03") {
            this.editor.finish("^C");
            this.shell.env.set("?", "130");
            this.editor.start(this.shell.prompt);
        } else if (key === "\x04" && this.editor.text === "") {
            this.write("exit\r\n");
            this.finish();
        } else {
            this.editor.key(key === "\x04" ? "\x1b[3~" : key);
        }
    }

    private async enter() {
        const line = this.editor.text;
        this.editor.finish();
        if (line.trim() && this.shell.history.at(-1) !== line) this.shell.history.push(line);
        const running = (this.running = new AbortController());
        await this.shell.run(line, running.signal);
        this.running = undefined;
        if (this.shell.ended) return this.finish();
        if (running.signal.aborted) this.write("^C\r\n");
        this.editor.start(this.shell.prompt);
        this.input("");
    }

    private finish() {
        this.close();
        this.onEnd();
    }
}
