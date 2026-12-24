import { joinPath, resolvePath } from "../world/files";
import type { Tree } from "../world/tree";
import type { Part, Word } from "./parse";

export interface Surroundings {
    files: Tree;
    cwd: string;
    env: Map<string, string>;
}

const escaped = (text: string) => text.replace(/[.+^${}()|\\]/g, "\\$&");

/** The pattern of a shell (* ? [a-z]) as an expression. */
export const pattern = (glob: string) => new RegExp(`^${escaped(glob).replace(/\*/g, ".*").replace(/\?/g, ".").replace(/\[!/g, "[^")}$`);

const isPattern = (text: string) => /[*?]|\[[^\]]+\]/.test(text);

/** The paths that fit, as they were typed: relative ones stay relative. */
export function glob(text: string, { files, cwd }: Surroundings): string[] {
    let found = [text.startsWith("/") ? "/" : ""];
    for (const step of text.split("/").filter(Boolean)) {
        found = found.flatMap((dir) => {
            const at = resolvePath(dir || ".", cwd);
            const as = (name: string) => (dir ? joinPath(dir, name) : name);
            if (!isPattern(step)) return files.find(resolvePath(step, at)) ? [as(step)] : [];
            const node = files.find(at);
            const names = node?.kind === "dir" ? [...node.entries.keys()].sort() : [];
            return names.filter((n) => pattern(step).test(n) && (step.startsWith(".") || !n.startsWith("."))).map(as);
        });
    }
    return found;
}

function text({ text, quote }: Part, env: Surroundings["env"]): string {
    return quote === "'" ? text : text.replace(/\$(?:\{(\w+)\}|(\w+|\?))/g, (_, braced?: string, plain?: string) => env.get(braced ?? plain!) ?? "");
}

/** What a word stands for: one text, or all paths that a pattern fits. */
export function expand(word: Word, around: Surroundings): string[] {
    const first = word[0];
    const home = around.env.get("HOME") ?? "/";
    const parts = word.map((p) => ({ ...p, text: text(p, around.env) }));
    if (first?.quote === "" && /^~(\/|$)/.test(first.text)) parts[0]!.text = home + first.text.slice(1);
    const whole = parts.map((p) => p.text).join("");
    if (whole === "" && word.every((p) => p.quote === "")) return [];
    if (!parts.some((p) => p.quote === "" && isPattern(p.text))) return [whole];
    const found = glob(whole, around);
    return found.length > 0 ? found : [whole];
}
