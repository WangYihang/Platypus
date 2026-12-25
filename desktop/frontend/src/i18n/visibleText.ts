// Finds text for the user that is written in the code and not in a locale
// file. It cannot know what is shown, so it goes by the place and by how a
// string looks; the walk over the pages in Chinese (e2e) finds the rest.

import names from "./names.json";
import { type Node, type Source, stringParts, walk } from "./sources";

// Attributes, and properties of an object, that hold text for the user.
const TEXT_NAMES =
    /^(title|label|placeholder|alt|aria-(label|description|roledescription|valuetext)|description|subtitle|header|heading|message|hint|help|tooltip|note|empty|caption|summary|text|search|reason|(confirm|submit|cancel|action)Label)$/;
// Those of an element, which in an object are often a colour.
const TEXT_ATTRIBUTES = /^(error|warning)$/;
// Those that never do.
const CODE_NAMES =
    /^(className|class|style|id|key|href|src|to|path|type|role|d|viewBox|name|value|htmlFor|data-.+|aria-(labelledby|describedby|controls)|queryKey|accessorKey|gridTemplateColumns|gridTemplate.*|transition|animation|noun|font.*|keys|boxShadow|background.*|border.*|k)$/i;
const CODE_CALLS = /^(cn|cva|clsx|page|withTexts|word|t|querySelector(All)?|closest|matches|addEventListener|removeEventListener|getItem|setItem|removeItem|createElement|matchMedia|RegExp|includes|startsWith|endsWith|indexOf|split|replace|replaceAll|join|get|set|has|append|test|format)$/;

const LETTERS = /\p{L}{2,}/u;
// "Host", "Not found", Chinese, or lower case with a word that only sentences
// have.
const PROSE = /^\W*[A-Z][a-z]+(\W*$|[ ,.:;!?…'’-])|\b[a-z]+ (?:the|a|an|of|to|is|are|was|were|has|have|in|on|at|for|and|or|not|no|by|with|from|as|it|its|this|that|cannot|yet)\b|\b(?:the|a|of|to|no|not|in|on|and|or|for|by|with|from|as) [a-z]+|[a-z]{2} ?…$|\p{Script=Han}/u;

const NAMES = new RegExp(`(?<![\\p{L}\\d])(?:${names.map((n) => n.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("|")})(?![\\p{L}\\d])`, "gu");

// https://…, var(--color), /etc/passwd, hosts:exec, common:actions.save, SSH, sys-info, 5m
const CODE = /\w+:\/\/\S*|\bvar\(\S+|(?<![\p{L}\d])[~.]?\/[\w.*-]+[\w./*-]*|\b[a-z_]+:[a-z][\w.-]*|\b[A-Z][A-Z\d]+s?\b|\b[a-z\d]+(?:[-_.][a-z\d]+)+\b|\d\w*/gu;

/** Whether a text has words to translate, apart from names and code. */
export const hasWords = (text: string) => LETTERS.test(text.replace(CODE, " ").replace(NAMES, " "));

export function visibleText({ program, code }: Source): string[] {
    const found: string[] = [];
    const lines = code.split("\n");
    const ignored = (node: Node) => {
        const line = code.slice(0, node.start).split("\n").length - 1;
        return [lines[line], lines[line - 1]].some((l) => /i18n-ignore: \w/.test(l ?? ""));
    };
    const report = (node: Node, text: string) => {
        if (hasWords(text) && !ignored(node)) found.push(text.replace(/\s+/g, " ").trim());
    };
    walk(program, (node, parents) => {
        if (/^(TS|Import|Export(All|Named)Declaration$)/.test(node.type)) return node.type === "ExportNamedDeclaration" || VALUES.has(node.type);
        if (node.type === "JSXText") return report(node, String(node.value));
        const parts = stringParts(node);
        if (parts.length === 0) return;
        const place = placeOf(node, parents);
        if (place === "code") return;
        for (const part of parts) if (place === "text" || PROSE.test(part)) report(node, part);
    });
    return found;
}

// Values with a type around them: x as T, x satisfies T, x!.
const VALUES = new Set(["TSAsExpression", "TSSatisfiesExpression", "TSNonNullExpression"]);

const nameOf = (node: unknown): string => {
    const { name, value } = (node ?? {}) as Record<string, unknown>;
    return typeof name === "string" ? name : typeof value === "string" ? value : "";
};

type Place = "text" | "code" | "unknown";

const byName = (name: string, more?: RegExp): Place | undefined => {
    if (TEXT_NAMES.test(name) || more?.test(name)) return "text";
    return CODE_NAMES.test(name) ? "code" : undefined;
};

const argument = (call: Node, child: Node): Place | undefined => {
    const callee = call.callee as Node;
    if (child === callee) return undefined;
    const member = callee.type === "MemberExpression";
    const method = nameOf(member ? callee.property : callee);
    const object = member ? nameOf(callee.object) : "";
    if (method === "toast" || object === "toast") return "text";
    return object === "console" || CODE_CALLS.test(method) ? "code" : "unknown";
};

const property = (node: Node, child: Node) => (child === node.key ? "code" : byName(nameOf(node.key)));
const unknown = () => "unknown" as const;

// What a node says of a string in its child; nothing if the node around it
// has to say.
const PLACES: Record<string, (node: Node, child: Node) => Place | undefined> = {
    // "a" + b is text, x === "a" is not.
    BinaryExpression: (node) => (node.operator === "+" ? undefined : "code"),
    SwitchCase: (node, child) => (child === node.test ? "code" : "unknown"),
    MemberExpression: (node, child) => (child === node.property ? "code" : undefined),
    ConditionalExpression: (node, child) => (child === node.test ? "code" : undefined),
    Property: property,
    PropertyDefinition: property,
    JSXAttribute: (node) => byName(nameOf(node.name), TEXT_ATTRIBUTES) ?? "unknown",
    CallExpression: argument,
    NewExpression: argument,
    JSXElement: unknown,
    ReturnStatement: unknown,
    ArrowFunctionExpression: unknown,
    VariableDeclarator: unknown,
};

function placeOf(node: Node, parents: readonly Node[]): Place {
    let child = node;
    for (const parent of parents.toReversed()) {
        const place = PLACES[parent.type]?.(parent, child);
        if (place) return place;
        child = parent;
    }
    return "unknown";
}
