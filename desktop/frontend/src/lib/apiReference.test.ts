import { describe, expect, it } from "vitest";
import { type Spec, readReference } from "./apiReference";

const op = { operationId: "tag", summary: "Tag", tags: ["hosts"], security: [{}], responses: {} };
const read = (operation: object, definitions: Spec["definitions"] = {}) =>
    readReference({ tags: [{ name: "hosts", description: "", "x-title": "Hosts" }], paths: { "/hosts/{hid}": { post: { ...op, ...operation } } }, definitions })[0]?.operations[0];

describe("readReference", () => {
    it("leaves out what only the web UI needs, and a group without routes", () => {
        expect(read({ "x-web-ui": true })).toBeUndefined();
    });

    it("says who may call a route", () => {
        expect(read({ "x-permissions": ["hosts:read"] })).toMatchObject({ caller: "token", permissions: ["hosts:read"], administrator: false });
        expect(read({ "x-session-only": true, "x-administrator": true })).toMatchObject({ caller: "session", administrator: true });
        expect(read({ security: undefined })?.caller).toBe("anybody");
    });

    it("follows references, and ends where a type is inside of itself", () => {
        const answer = read({ responses: { 200: { description: "OK", schema: { type: "array", items: { $ref: "#/definitions/tree" } } }, 404: { description: "none", schema: { $ref: "#/definitions/error" } } } }, {
            tree: { type: "object", required: ["name"], properties: { name: { type: "string", description: "Its\nname (#12).", enum: ["a"] }, children: { type: "array", items: { $ref: "#/definitions/tree" }, "x-nullable": true } } },
            error: { type: "object", properties: { error: { type: "string" }, code: { type: "string" }, missing: { type: "object", additionalProperties: { type: "integer" } } } },
        });
        expect(answer?.answers).toEqual([{ status: "200", description: "OK", type: "object[]", nullable: false, values: [], fields: [
            { name: "name", required: true, description: "Its name.", type: "string", nullable: false, values: ["a"], fields: [] },
            { name: "children", required: false, description: "", type: "object[]", nullable: true, values: [], fields: [] },
        ] }]);
        expect(answer?.errors[0]?.fields).toMatchObject([{ name: "missing", type: "map of integer" }]);
    });

    it("writes a request for the shell", () => {
        const made = read({
            consumes: ["application/json"], "x-example": { note: "it's" }, "x-samples": [{ lang: "python", source: "x" }],
            parameters: [
                { name: "hid", in: "path", type: "string", required: true, "x-example": "1" }, { name: "tag", in: "query", type: "array", items: { type: "string" }, "x-example": ["a=b", "c"] },
                { name: "limit", in: "query", type: "integer" }, { name: "body", in: "body", schema: { type: "object" } },
            ],
        });
        expect(made?.samples).toEqual([
            { lang: "curl", source: `curl -sS --fail-with-body -X POST "$SERVER/hosts/$HOST?tag=a%3Db&tag=c" \\\n  -H "Authorization: Bearer $TOKEN" \\\n  -H 'Content-Type: application/json' \\\n  -d '{"note":"it'\\''s"}'` },
            { lang: "python", source: "x" },
        ]);
    });
});
