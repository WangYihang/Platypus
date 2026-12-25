import type { Completion } from "./complete";

/** Two columns for what is written wide, such as Chinese. */
const widthOf = (char: string) => (/[\u1100-\u115f\u2e80-\ua4cf\uac00-\ud7a3\uf900-\ufaff\ufe30-\ufe6f\uff00-\uff60\uffe0-\uffe6]|\p{Extended_Pictographic}/u.test(char) ? 2 : 1);
// oxlint-disable-next-line no-control-regex
const visible = (text: string) => text.replace(/\x1b\[[\d;]*m/g, "");

export interface Terminal {
    write: (text: string) => void;
    columns: () => number;
}

/** What a key sends, without the letters. */
const KEYS: Record<string, keyof LineEditor> = {
    "\x01": "home", "\x1b[H": "home", "\x1bOH": "home", "\x1b[1~": "home", "\x05": "toEnd", "\x1b[F": "toEnd", "\x1bOF": "toEnd", "\x1b[4~": "toEnd",
    "\x02": "left", "\x1b[D": "left", "\x1bOD": "left", "\x06": "right", "\x1b[C": "right", "\x1bOC": "right",
    "\x10": "older", "\x1b[A": "older", "\x1bOA": "older", "\x0e": "newer", "\x1b[B": "newer", "\x1bOB": "newer",
    "\x7f": "backspace", "\b": "backspace", "\x1b[3~": "deleteChar", "\x15": "killBefore", "\x0b": "killAfter", "\x17": "killWord", "\f": "clear", "\t": "tab",
    "\x1b[1;5D": "wordLeft", "\x1bb": "wordLeft", "\x1b[1;5C": "wordRight", "\x1bf": "wordRight",
};

/** The first key in what was typed or pasted. */
// oxlint-disable-next-line no-control-regex
export const firstKey = (data: string) => /^(?:\x1b\[[\d;]*[ -/]*[@-~]|\x1bO.|\x1b.|\r\n|[^])/u.exec(data)![0];

/** The line at the prompt, as one edits it in a terminal. */
export class LineEditor {
    private chars: string[] = [];
    private at = 0;
    private row = 0;
    private prompt = "";
    private recalled = 0;
    private draft = "";
    private tabs = 0;

    constructor(
        private readonly terminal: Terminal,
        private readonly history: readonly string[],
        private readonly complete: (line: string) => Completion,
    ) {}

    get text() {
        return this.chars.join("");
    }

    start(prompt: string) {
        this.prompt = prompt;
        this.recalled = this.history.length;
        this.row = 0;
        this.set("");
    }

    key(key: string) {
        const action = KEYS[key];
        this.tabs = action === "tab" ? this.tabs + 1 : 0;
        if (action) (this[action] as () => void)();
        else if (!/^[\x00-\x1f]/.test(key)) this.insert(key); // oxlint-disable-line no-control-regex
        this.draw();
    }

    /** Leaves the line as it is and goes to the next one. */
    finish(sign = "") {
        this.at = this.chars.length;
        this.draw();
        this.terminal.write(`${sign}\r\n`);
    }

    insert(text: string) {
        const added = Array.from(text);
        this.chars.splice(this.at, 0, ...added);
        this.at += added.length;
    }

    home() {
        this.at = 0;
    }
    toEnd() {
        this.at = this.chars.length;
    }
    left() {
        this.at = Math.max(0, this.at - 1);
    }
    right() {
        this.at = Math.min(this.chars.length, this.at + 1);
    }
    wordLeft() {
        this.at = this.text.length === 0 ? 0 : /\S*\s*$/.exec(this.before)!.index;
    }
    wordRight() {
        this.at += /^\s*\S*/.exec(this.chars.slice(this.at).join(""))![0].length;
    }
    backspace() {
        if (this.at > 0) this.chars.splice(--this.at, 1);
    }
    deleteChar() {
        this.chars.splice(this.at, 1);
    }
    killBefore() {
        this.chars.splice(0, this.at);
        this.at = 0;
    }
    killAfter() {
        this.chars.length = this.at;
    }
    killWord() {
        const to = this.at;
        this.wordLeft();
        this.chars.splice(this.at, to - this.at);
    }
    clear() {
        this.terminal.write("\x1b[H\x1b[2J");
        this.row = 0;
    }

    older() {
        if (this.recalled === 0) return;
        if (this.recalled === this.history.length) this.draft = this.text;
        this.set(this.history[--this.recalled]!);
    }
    newer() {
        if (this.recalled === this.history.length) return;
        this.set(this.history[++this.recalled] ?? this.draft);
    }

    /** Completes what is clear; the second time in a row it shows what there is. */
    tab() {
        const { choices, start } = this.complete(this.before);
        if (choices.length === 0) return;
        let common = choices[0]!;
        for (const c of choices) while (!c.startsWith(common)) common = common.slice(0, -1);
        const typed = this.before.slice(start);
        if (common.length > typed.length) {
            const from = Array.from(this.before.slice(0, start)).length;
            this.chars.splice(from, this.at - from);
            this.at = from;
            this.insert(common);
        } else if (choices.length > 1 && this.tabs > 1) {
            this.finish();
            this.terminal.write(`${choices.map((c) => c.trim().replace(/(.)\/$/, "$1").split("/").pop()).join("  ")}\r\n`);
            this.row = 0;
        }
    }

    private get before() {
        return this.chars.slice(0, this.at).join("");
    }

    private set(line: string) {
        this.chars = Array.from(line);
        this.at = this.chars.length;
        this.draw();
    }

    /** Where the cursor is after the prompt and some characters, counting lines that are broken. */
    private place(chars: string[]): { row: number; column: number } {
        const columns = Math.max(2, this.terminal.columns());
        let [row, column] = [0, 0];
        for (const char of [...Array.from(visible(this.prompt)), ...chars]) {
            const width = widthOf(char);
            if (column + width > columns) [row, column] = [row + 1, 0];
            column += width;
        }
        return column === columns ? { row: row + 1, column: 0 } : { row, column };
    }

    private draw() {
        const end = this.place(this.chars);
        const cursor = this.place(this.chars.slice(0, this.at));
        const up = this.row > 0 ? `\x1b[${this.row}A` : "";
        // A terminal waits at the end of a full line; the cursor has to be on the next one.
        const wrapped = end.column === 0 && end.row > 0 ? "\r\n" : "";
        const back = end.row > cursor.row ? `\x1b[${end.row - cursor.row}A` : "";
        this.terminal.write(`${up}\r\x1b[J${this.prompt}${this.text}${wrapped}${back}\r${cursor.column > 0 ? `\x1b[${cursor.column}C` : ""}`);
        this.row = cursor.row;
    }
}
