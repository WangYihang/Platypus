import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { test } from "node:test";

import { Ajv } from "ajv";

import { type Spec, readReference } from "../../desktop/frontend/src/lib/apiReference.ts";
import { read } from "../src/lib/data.ts";

const spec = JSON.parse(read("docs/swagger.json"));
const operations = readReference(spec as Spec).flatMap((g) => g.operations);

/** The arguments that a shell gives to curl, for each command. */
function run(commands: string[]): string[][] {
    const script = `SERVER=https://server TOKEN=token PROJECT=pid HOST=hid AGENT=aid\ncurl() { printf '%s\\0' "$@"; printf '\\1\\0'; }\n${commands.join("\n")}`;
    const words = execFileSync("sh", ["-eu"], { input: script, encoding: "utf8" }).split("\0");
    return words.join("\0").split("\0\x01\0").slice(0, -1).map((c) => c.split("\0"));
}

// A field that the server does not know is a mistake here, so no object may have others.
const strict = (node: unknown): unknown => {
    if (Array.isArray(node)) return node.map(strict);
    if (typeof node !== "object" || !node) return node;
    const made = Object.fromEntries(Object.entries(node).map(([k, v]) => [k, strict(v)]));
    return "properties" in made && !("additionalProperties" in made) && made.type === "object" ? { ...made, additionalProperties: false } : made;
};
const ajv = new Ajv({ strict: false, coerceTypes: false, validateFormats: false });
ajv.addSchema({ $id: "api", definitions: strict(spec.definitions) });
const wrongIn = (schema: object, value: unknown) => {
    const check = ajv.compile(JSON.parse(JSON.stringify(strict(schema)).replaceAll('"#/definitions/', '"api#/definitions/')));
    return check(value) ? "" : ajv.errorsText(check.errors);
};

test("the curl command of every route is a request that its description allows", () => {
    const commands = run(operations.map((o) => o.samples[0]?.source ?? ""));
    assert.equal(commands.length, operations.length);
    const wrong: string[] = [];
    operations.forEach((o, i) => {
        const args = commands[i] ?? [], say = (what: string) => wrong.push(`${o.id}: ${what}`);
        const after = (flag: string) => args.flatMap((a, n) => (args[n - 1] === flag ? [a] : []));
        const url = new URL(args.find((a) => a.startsWith("https:")) ?? ""), described = spec.paths[o.path][o.method.toLowerCase()];
        const headers = new Map(after("-H").map((h) => [h.slice(0, h.indexOf(":")), h.slice(h.indexOf(":") + 2)]));
        if ((after("-X")[0] ?? "GET") !== o.method) say("another method");
        if (!new RegExp(`^${o.path.replace(/\{\w+\}/g, "[^/]+")}$`).test(url.pathname)) say(`${url.pathname} is another path`);
        if (headers.has("Authorization") !== Boolean(described.security?.length)) say("a token where none is needed, or none where one is");
        const parameters = described.parameters ?? [];
        for (const name of url.searchParams.keys()) if (!parameters.some((p: { name: string; in: string }) => p.in === "query" && p.name === name)) say(`no parameter ${name}`);
        for (const p of parameters) {
            if (p.in === "body") {
                const [data] = after("-d");
                if (data !== undefined) { const why = wrongIn(p.schema, JSON.parse(data)); if (why) say(why); } else if (p.required && !after("--data-binary").length) say("no body");
                if (data !== undefined && headers.get("Content-Type") !== described.consumes[0]) say("another type of body");
                continue;
            }
            const values = p.in === "query" ? url.searchParams.getAll(p.name) : p.in === "header" ? [headers.get(p.name)].filter((v) => v !== undefined) : ["is in the path"];
            if (p.required && !values.some(Boolean)) say(`no ${p.name}`);
            const { type, enum: allowed } = p.items ?? p;
            for (const v of p.in === "path" ? [] : values) {
                if (allowed && !allowed.includes(v)) say(`${p.name}=${v} is not allowed`);
                if (type === "integer" && !/^-?\d+$/.test(v) || type === "boolean" && !/^(true|false)$/.test(v)) say(`${p.name}=${v} is no ${type}`);
            }
        }
    });
    assert.deepEqual(wrong, []);
});

const SOCKETS = ["open_terminal", "connect_tunnel"];
test("every route is there, with a title and an answer", () => {
    const all = Object.values<Record<string, { operationId: string; "x-web-ui"?: boolean }>>(spec.paths).flatMap((m) => Object.values(m));
    assert.deepEqual(operations.map((o) => o.id).sort(), all.filter((o) => !o["x-web-ui"]).map((o) => o.operationId).sort());
    for (const o of operations) assert.ok(o.title && (o.answers.length || SOCKETS.includes(o.id)), o.id);
});
