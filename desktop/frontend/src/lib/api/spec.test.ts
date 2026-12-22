import { expect, it } from "vitest";

import swagger from "../../../../../docs/swagger.json?raw";

// The types of this folder are written by hand. The fields of each must
// be together in one type of the API description, so a field that the
// server renames or drops fails here (#546). A field the UI leaves out is
// fine, and so is a type that only the UI has if it is listed below.

const agentJSON = "the server passes on JSON of the agent and does not describe it";
const exceptions: Record<string, string> = {
    HostEnvSnapshot: agentJSON,
    HostEnvProcess: agentJSON,
    HostEnvFile: agentJSON,
    SecurityCheckResult: agentJSON,
    AuditorResult: agentJSON,
    AuditCoverage: agentJSON,
    MarketplaceRefreshStatus: "described as any: it can also be the text never_synced",
    BulkTaskRequest: "the request of a task as the server stores it: one of several",
    ProjectMember: "described after #563",
};

/** Arguments of functions and query parameters are not types of the API. */
const argument = /(Args|Options|Opts|Query|Filter)$/;

const files = import.meta.glob<string>("./**/*.ts", { query: "?raw", import: "default", eager: true });

/** The names of an interface's own fields. */
function fieldsOf(source: string, start: number): string[] {
    let depth = 1;
    let own = "";
    for (let i = start; depth > 0 && i < source.length; i++) {
        if (source[i] === "{") depth++;
        if (source[i] === "}") depth--;
        if (depth === 1) own += source[i];
    }
    return [...own.matchAll(/^\s*(\w+)\??:/gm)].map((m) => m[1]);
}

function uiTypes(): [string, string[]][] {
    return Object.entries(files)
        .filter(([path]) => !path.includes(".test."))
        .flatMap(([, text]) => {
            const source = text.replace(/\/\*[\s\S]*?\*\/|\/\/.*/g, "");
            return [...source.matchAll(/export interface (\w+)[^{]*\{/g)].map((m): [string, string[]] => [
                m[1],
                fieldsOf(source, m.index + m[0].length),
            ]);
        })
        .filter(([name]) => !argument.test(name));
}

/** The fields of every object in the description, named or inline. */
function apiTypes(node: unknown, out: Set<string>[] = []): Set<string>[] {
    if (typeof node !== "object" || node === null) return out;
    const { properties } = node as { properties?: object };
    if (typeof properties === "object") out.push(new Set(Object.keys(properties)));
    for (const child of Object.values(node)) apiTypes(child, out);
    return out;
}

it("has only fields that the API description has", () => {
    const api = apiTypes(JSON.parse(swagger));
    const ui = uiTypes();
    expect(ui.length).toBeGreaterThan(150);
    const unknown = ui.filter(([, fields]) => !api.some((type) => fields.every((f) => type.has(f)))).map(([name]) => name);
    expect(unknown.toSorted()).toEqual(Object.keys(exceptions).toSorted());
});
