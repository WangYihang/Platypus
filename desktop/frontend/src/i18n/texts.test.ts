// @vitest-environment node
import { describe, expect, it } from "vitest";

import { FRAME_TEXTS } from ".";
import { type Node, SOURCES, stringParts, walk } from "./sources";
import { nth } from "@/lib/list";

const FILES: Record<string, object> = import.meta.glob("./locales/*/*.json", { import: "default", eager: true });

type Texts = Map<string, string>;

// Only in Chinese: English shows what the server and plugins sent. A test in
// scripts/finding_texts compares the two. The details are loaded with the frame.
const FINDINGS = "findings";
const CHINESE_ONLY = [FINDINGS, "details"];

function flat(value: object, prefix: string, into: Texts): Texts {
    for (const [key, v] of Object.entries(value)) {
        if (typeof v === "string") into.set(prefix + key, v);
        else flat(v as object, `${prefix}${key}.`, into);
    }
    return into;
}

// By language, "namespace:key".
const texts = (lang: string): Texts => {
    const all: Texts = new Map();
    for (const [path, content] of Object.entries(FILES)) {
        const [, l, ns] = /locales\/([^/]+)\/(\w+)\.json$/.exec(path)!;
        if (l === lang && !CHINESE_ONLY.includes(ns!)) flat(content, `${ns}:`, all);
    }
    return all;
};
const en = texts("en-US");
const zh = texts("zh-CN");

// The name of an action may end like one.
const PLURAL = /(?<!^activities:kind\..*)_(zero|one|two|few|many|other)$/;
const singular = (key: string) => key.replace(PLURAL, "");
const keys = new Set([...en.keys()].map(singular));
const namespaces = new Set([...[...keys].map((k) => k.split(":")[0]), FINDINGS]);

/** What of a text a program fills in: {{values}} and <tags>. */
const parts = (text: string) => [...new Set(text.match(/\{\{\s*[\w.]+|<\/?\w+(?=\/?>)/g) ?? [])].sort().join(" ");

describe("the texts in both languages", () => {
    it("have the same files, but for the findings and details", () => {
        const of = (lang: string) => Object.keys(FILES).flatMap((p) => (p.includes(lang) ? [p.slice(p.lastIndexOf("/") + 1, -5)] : []));
        expect(of("zh-CN").sort()).toEqual([...of("en-US"), ...CHINESE_ONLY].sort());
    });

    it("have the same keys", () => {
        expect([...new Set([...zh.keys()].map(singular))].sort()).toEqual([...keys].sort());
    });

    it.each([
        ["en-US", en],
        ["zh-CN", zh],
    ])("have in %s every plural form of the language, and no other", (lang, all) => {
        const needed = new Intl.PluralRules(lang).resolvedOptions().pluralCategories.map((c) => `_${c}`).sort();
        const forms = Map.groupBy([...all.keys()].filter((k) => PLURAL.test(k)), singular);
        const wrong = [...forms].filter(([, has]) => has.map((k) => PLURAL.exec(k)![0]).sort().join() !== needed.join());
        expect(wrong).toEqual([]);
        // Both languages count the same keys.
        const other = new Set([...(all === en ? zh : en).keys()].filter((k) => PLURAL.test(k)).map(singular));
        expect([...forms.keys()].filter((k) => !other.has(k))).toEqual([]);
    });

    it("have the same values and tags", () => {
        const wrong = [...zh].flatMap(([key, text]) => {
            const english = en.get(key) ?? "";
            return parts(text) === parts(english) ? [] : [`${key}: "${parts(english)}" is "${parts(text)}" in Chinese`];
        });
        expect(wrong).toEqual([]);
    });
});

/** The keys a file names: whole, or a group whose last part the code has. */
function named(program: Node): { keys: Set<string>; groups: Set<string> } {
    const found = { keys: new Set<string>(), groups: new Set<string>() };
    walk(program, (node, parents) => {
        const [first, ...more] = stringParts(node);
        if (!first || !namespaces.has(first.split(":")[0])) return;
        if (more.length > 0) {
            if (first.includes(".")) found.groups.add(first.slice(0, first.lastIndexOf(".") + 1));
        } else if (keys.has(first)) found.keys.add(first);
        else if (isWordGroup(node, parents)) found.groups.add(`${first}.`);
    });
    return found;
}

const isWordGroup = (node: Node, parents: readonly Node[]) => {
    const call = parents.at(-1);
    return call?.type === "CallExpression" && ["word", "translated", "findingTexts"].includes(String((call.callee as Node).name)) && (call.arguments as Node[])[0] === node;
};

const NAMED = new Map([...SOURCES].map(([file, s]) => [file, named(s.program)]));

it("have < and > as they are: they are no HTML", () => {
    expect([...en, ...zh].filter(([, text]) => /&(lt|gt|amp|quot|#\d+);/.test(text))).toEqual([]);
});

// "3 天前" would need a space before it, "几秒前" none.
it("a relative time comes after punctuation in Chinese", () => {
    expect([...zh].filter(([, text]) => /\p{Script=Han} <time\/>/u.test(text))).toEqual([]);
});

it("every key is used", () => {
    const used = [...NAMED.values()];
    const unused = [...keys].filter((k) => !used.some((u) => u.keys.has(k) || [...u.groups].some((g) => k.startsWith(g))));
    expect(unused).toEqual([]);
});

describe("texts are loaded with the code that uses them", () => {
    const resolve = (from: string, to: string): string | undefined => {
        const path = to.startsWith("@/") ? to.slice(2) : to.startsWith(".") ? new URL(to, `http://x/${from}`).pathname.slice(1) : null;
        if (path === null) return undefined;
        return [path, `${path}.ts`, `${path}.tsx`, `${path}/index.ts`, `${path}/index.tsx`].find((p) => SOURCES.has(p));
    };
    const imports = (file: string) => {
        const { module } = SOURCES.get(file)!;
        const from = [
            ...module.staticImports.filter((i) => i.entries.length === 0 || i.entries.some((e) => !e.isType)).map((i) => i.moduleRequest.value),
            ...module.staticExports.flatMap((e) => e.entries.flatMap((x) => (x.moduleRequest && !x.isType ? [x.moduleRequest.value] : []))),
        ];
        return from.flatMap((to) => resolve(file, to) ?? []);
    };
    /** The namespaces of a file and everything it imports. */
    const needs = (entry: string) => {
        const files = new Set([entry]);
        // A set also visits what is added on the way.
        for (const file of files) for (const next of imports(file)) files.add(next);
        const found = [...files].flatMap((f) => [...NAMED.get(f)!.keys, ...NAMED.get(f)!.groups].map((k) => nth(k.split(":"), 0)));
        return new Set(found);
    };

    it("of the frame, in FRAME_TEXTS", () => {
        expect([...needs("main.tsx")].sort()).toEqual([...FRAME_TEXTS].sort());
    });

    // page(() => import("./X"), "hosts") or withTexts(() => import("./X"), "hosts")
    it("of a part that is loaded later, beside its import()", () => {
        const wrong: string[] = [];
        for (const [file, { program }] of SOURCES) {
            walk(program, (node, parents) => {
                if (node.type !== "ImportExpression") return;
                const part = resolve(file, stringParts(node.source as Node)[0] ?? "");
                if (!part) return;
                const call = parents.findLast((p) => p.type === "CallExpression" && ["page", "withTexts"].includes(String((p.callee as Node).name)));
                const given = ((call?.arguments ?? []) as Node[]).flatMap(stringParts).sort();
                const needed = [...needs(part)].filter((ns) => !(FRAME_TEXTS as string[]).includes(ns)).sort();
                if (given.join() !== needed.join()) {
                    wrong.push(`${file}: import("${part}") needs the texts [${needed.join(", ")}] and is given [${given.join(", ")}]`);
                }
            });
        }
        expect(wrong).toEqual([]);
    });
});
