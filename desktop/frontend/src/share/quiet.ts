import type { Terminal } from "@xterm/xterm";

// A guest's terminal reads the same output as the owner's. When the host asks
// a terminal what it is, the owner's answers; a second answer would end up in
// the shell as if it was typed.

const QUESTIONS = [
    { final: "c" }, { prefix: ">", final: "c" }, { prefix: "=", final: "c" }, // what are you
    { final: "n" }, { prefix: "?", final: "n" }, // where is the cursor
    { intermediates: "$", final: "p" }, { prefix: "?", intermediates: "$", final: "p" }, // is this mode set
];
/** Colours, which can be set in the same way. */
const COLOURS = [4, 10, 11, 12];

/** Keeps term from answering the host. */
export function keepQuiet(term: Terminal): void {
    for (const id of QUESTIONS) term.parser.registerCsiHandler(id, () => true);
    term.parser.registerDcsHandler({ intermediates: "$", final: "q" }, () => true);
    for (const colour of COLOURS) term.parser.registerOscHandler(colour, (data) => data.includes("?"));
}

/** What a terminal says by itself when it gets and loses the keyboard. */
export const isFocusReport = (data: string) => data === "\x1b[I" || data === "\x1b[O";
