import { type Command, Failure, options } from "./command";
import { edited, linesOf, regular } from "./text";

/** A line by its number, the last line ($), or the lines that fit an expression. */
type Address = number | "$" | RegExp;
interface Step {
    from?: Address;
    to?: Address;
    /** The new line; undefined takes it out. */
    apply: (line: string, print: (line: string) => void) => string | undefined;
}

const ADDRESS = String.raw`(\d+|\$|/(?:\\.|[^/\\])*/)`;
const STEP = new RegExp(String.raw`^\s*(?:${ADDRESS}(?:,${ADDRESS})?)?\s*(?:([pd])|s([^\w\s\\])((?:\\.|(?!\4).)*)\4((?:\\.|(?!\4).)*)\4([gIip]*))\s*(?:;|$)`);

function address(text: string | undefined, extended: boolean): Address | undefined {
    if (text === undefined || text === "$") return text;
    return text.startsWith("/") ? regular(text.slice(1, -1).replaceAll("\\/", "/"), extended) : Number(text);
}

/** & and \1 of sed as $& and $1. */
const replacement = (text: string) =>
    text.replace(/\$/g, "$$$$").replace(/\\(.)|&/g, (_, c?: string) => (c === undefined ? "$&" : /\d/.test(c) ? `$${c}` : c === "n" ? "\n" : c));

function substitute(old: string, fresh: string, flags: string, extended: boolean): Step["apply"] {
    const wanted = regular(old, extended, (flags.includes("g") ? "g" : "") + (/i/i.test(flags) ? "i" : ""));
    const text = replacement(fresh);
    return (line, print) => {
        const changed = line.replace(wanted, text);
        if (flags.includes("p") && line.search(wanted) >= 0) print(changed);
        return changed;
    };
}

function parse(script: string, extended: boolean): Step[] {
    const steps: Step[] = [];
    let left = script;
    while (left.trim() !== "") {
        const found = STEP.exec(left);
        if (!found) throw new Failure(`the demo knows s/old/new/, p and d, not '${left.trim()}'`);
        const [all, from, to, letter, by = "/", old = "", fresh = "", flags = ""] = found;
        left = left.slice(all.length);
        const plain = (text: string) => text.replaceAll(`\\${by}`, by);
        const apply: Step["apply"] =
            letter === "d" ? () => undefined : letter === "p" ? (line, print) => (print(line), line) : substitute(plain(old), plain(fresh), flags, extended);
        steps.push({ from: address(from, extended), to: address(to, extended), apply });
    }
    return steps;
}

/** Whether a step is for a line; a range is remembered from its first line to its last. */
function chooser(step: Step, last: number) {
    let within = false;
    const fits = (at: Address, line: string, n: number) => (at instanceof RegExp ? line.search(at) >= 0 : n === (at === "$" ? last : at));
    return (line: string, n: number) => {
        const { from, to } = step;
        if (from === undefined) return true;
        if (within) {
            within = !fits(to!, line, n);
            return true;
        }
        const first = fits(from, line, n);
        within = first && to !== undefined && (typeof to !== "number" || to > n);
        return first;
    };
}

function change(text: string, steps: Step[], quiet: boolean): string {
    const lines = linesOf(text);
    const out: string[] = [];
    const chosen = steps.map((step) => ({ apply: step.apply, isFor: chooser(step, lines.length) }));
    for (const [i, original] of lines.entries()) {
        let line: string | undefined = original;
        for (const { apply, isFor } of chosen) {
            if (line !== undefined && isFor(line, i + 1)) line = apply(line, (l) => out.push(l));
        }
        if (line !== undefined && !quiet) out.push(line);
    }
    return out.map((l) => `${l}\n`).join("");
}

export const sed: Command = {
    help: "change text ('s/old/new/', '3d', -n '2,5p', -i for the file itself)",
    run(c) {
        const { has, value, rest } = options(c.args, "n i E r e:");
        const given = value("e");
        const [script, ...paths] = given === undefined ? rest : [given, ...rest];
        if (script === undefined) throw new Failure("usage: sed [-niE] SCRIPT [FILE]...");
        const steps = parse(script, has("E", "r"));
        return edited(c, paths, (text) => change(text, steps, has("n")), has("i"));
    },
};
