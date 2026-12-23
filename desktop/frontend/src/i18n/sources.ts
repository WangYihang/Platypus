// The code of the web UI as syntax trees, for the tests of its texts.

import { type ParseResult, parseSync } from "vite";

const RAW: Record<string, string> = import.meta.glob(["../**/*.{ts,tsx}", "!../**/*.test.{ts,tsx}", "!../{test,testing}/**"], {
    query: "?raw",
    import: "default",
    eager: true,
});

export interface Node {
    type: string;
    start: number;
    end: number;
    [property: string]: unknown;
}

export interface Source {
    code: string;
    program: Node;
    module: ParseResult["module"];
}

/** By path from src/. */
export const SOURCES = new Map<string, Source>(
    Object.entries(RAW).map(([path, code]) => {
        // This folder is "./", all others are "../".
        const file = path.startsWith("./") ? `i18n/${path.slice(2)}` : path.slice(3);
        const { program, module } = parseSync(file, code, { lang: file.endsWith("x") ? "tsx" : "ts" });
        return [file, { code, program: program as unknown as Node, module }];
    }),
);

const isNode = (v: unknown): v is Node => typeof v === "object" && v !== null && typeof (v as Node).type === "string";

/** Every node below one. A visit that returns false skips what is below. */
export function walk(node: Node, visit: (node: Node, parents: readonly Node[]) => boolean | void, parents: readonly Node[] = []) {
    if (visit(node, parents) === false) return;
    const below = [...parents, node];
    for (const value of Object.values(node)) {
        for (const child of Array.isArray(value) ? value : [value]) if (isNode(child)) walk(child, visit, below);
    }
}

/** The text of a string or the fixed parts of a template, else nothing. */
export function stringParts(node: Node): string[] {
    if (node.type === "Literal") return typeof node.value === "string" ? [node.value] : [];
    if (node.type !== "TemplateLiteral") return [];
    return (node.quasis as { value: { cooked: string } }[]).map((q) => q.value.cooked);
}
