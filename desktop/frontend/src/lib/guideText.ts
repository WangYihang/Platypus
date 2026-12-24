// What is read out of the Markdown of docs/. The website takes this file too,
// so that a heading has the same address there and under Help.

export interface Heading {
    depth: number;
    text: string;
    id: string;
}

/** Blocks of code that follow each other directly, each in another of these languages, become tabs. */
export const CODE_LANGUAGES: Readonly<Record<string, string>> = { curl: "curl", python: "Python", go: "Go", ts: "TypeScript", "platypus-cli": "platypus-cli" };

/** The part of the address of a guide: "plugins/USERS.md" is "plugins/users". */
export const slugOf = (file: string) => file.replace(/\.md$/, "").toLowerCase().replaceAll("_", "-");

const FENCED = /^[ \t]*(```|~~~)[\s\S]*?^[ \t]*\1[ \t]*$/gm;

/** The text cut before each heading: what comes before the first one, then every section. */
export function sectionsOf(text: string): string[] {
    const hidden = text.replace(FENCED, (code) => " ".repeat(code.length));
    const starts = [...hidden.matchAll(/^#{1,6} .+$/gm)].map((m) => m.index);
    return [0, ...starts].map((from, i) => text.slice(from, starts[i]));
}

/** The headings, with the ids that GitHub gives them. */
export function headingsOf(text: string): Heading[] {
    const seen = new Map<string, number>();
    return sectionsOf(text).slice(1).map((section) => {
        const [, marks = "", raw = ""] = /^(#+) (.+)/.exec(section) ?? [];
        const words = raw.replace(/\[([^\]]+)\]\([^)]+\)/g, "$1").replaceAll("`", "").trim();
        const id = words.toLowerCase().replace(/[^\p{L}\p{N}\s_-]/gu, "").replace(/\s/g, "-");
        const before = seen.get(id) ?? 0;
        seen.set(id, before + 1);
        return { depth: marks.length, text: words, id: before ? `${id}-${before}` : id };
    });
}

/** Changes the target of [text](target), ![alt](target) and [name]: target, outside of code. */
export const mapLinks = (text: string, change: (target: string) => string) =>
    text
        .split(/(^[ \t]*(?:```|~~~)[\s\S]*?^[ \t]*(?:```|~~~)[ \t]*$|`[^`\n]+`)/m)
        .map((part, i) =>
            i % 2
                ? part
                : part
                      .replace(/(\]\()([^)\s]+)(\)|\s)/g, (_, a: string, target: string, end: string) => a + change(target) + end)
                      .replace(/^(\[[^\]]+\]:\s+)(\S+)/gm, (_, a: string, target: string) => a + change(target)),
        )
        .join("");

/** Joins the lines of Chinese text. A line break in Markdown shows as a space, which
 *  Chinese does not have between its characters or beside its punctuation. */
export function joined(text: string): string {
    // Only the builds call this. The patterns are in here so that no browser loads them:
    // Safari before 16.4 cannot read the lookbehind.
    const lineBreak = String.raw`(?:\n *|(?<=^>.*)\n> ?)`; // also one inside a quote
    const han = String.raw`\p{Script=Han}`;
    const wide = String.raw`[\u3000-\u303f\uff00-\uffef]`;
    const block = String.raw`[\s#>|-]|\* |\d+\. |` + "```";
    // Bold text and links keep their marks. Only beside a character: "。**" needs its space to be bold.
    const between = String.raw`(${han}(?:\*{1,2}|\]\([^)\s]*\))?|”)${lineBreak}(?=(?:\*{1,2}|\[)?${han}|“)`;
    const after = `(${wide})${lineBreak}(?!${block})`;
    const before = String.raw`(\S)${lineBreak}(?=${wide})`;
    return [between, after, before].reduce((t, pattern) => t.replace(new RegExp(pattern, "gmu"), "$1"), text);
}
