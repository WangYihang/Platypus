// Turns docs/swagger.json into the data of the API reference. The website and
// the Help of the server show the same, so this file imports nothing.

/** The part of a Swagger 2.0 schema that the server's description uses. */
interface Schema {
    $ref?: string;
    allOf?: Schema[];
    type?: string;
    description?: string;
    enum?: unknown[];
    items?: Schema;
    properties?: Record<string, Schema>;
    required?: string[];
    additionalProperties?: Schema | boolean;
    "x-nullable"?: boolean;
}
type Value = string | number | boolean;
interface SpecParameter extends Omit<Schema, "required"> {
    name: string;
    in: string;
    required?: boolean;
    schema?: Schema;
    "x-example"?: Value | Value[];
}
interface SpecOperation {
    operationId: string;
    summary: string;
    description?: string;
    tags: string[];
    consumes?: string[];
    produces?: string[];
    parameters?: SpecParameter[];
    responses: Record<string, { description: string; schema?: Schema }>;
    security?: unknown[];
    "x-permissions"?: string[];
    "x-administrator"?: boolean;
    "x-session-only"?: boolean;
    "x-web-ui"?: boolean;
    "x-example"?: unknown;
    "x-samples"?: Sample[];
}
export interface Spec {
    /** The groups. A description without them is of an older server. */
    tags?: { name: string; description: string; "x-title": string }[];
    paths: Record<string, Record<string, SpecOperation>>;
    definitions: Record<string, Schema>;
}

/** A piece of code; `lang` is curl, python, go, ts or platypus-cli. */
export interface Sample {
    lang: string;
    source: string;
}
/** What a value is: of a field, a parameter, a body or an answer. */
interface Shape {
    /** For people, such as "string[]". */
    type: string;
    nullable: boolean;
    values: string[];
    /** The fields of the object, or of the objects in the list or map. */
    fields: Field[];
}
export interface Field extends Shape {
    name: string;
    required: boolean;
    description: string;
}
export interface Parameter extends Field {
    in: "path" | "query" | "header";
    example?: Value | Value[];
}
export interface Body extends Shape {
    required: boolean;
    contentType: string;
    example?: unknown;
}
export interface Answer extends Shape {
    status: string;
    description: string;
}
export interface Operation {
    /** The operationId, also the name of the MCP tool where there is one. */
    id: string;
    method: string;
    path: string;
    title: string;
    description: string;
    /** Who may call it: anybody, or somebody with a token or only with a session. */
    caller: "anybody" | "token" | "session";
    administrator: boolean;
    /** All of them are needed. */
    permissions: string[];
    parameters: Parameter[];
    body?: Body;
    /** The content types of the answer, the usual one first; an error is always JSON. */
    produces: string[];
    answers: Answer[];
    /** `fields` are those that this error has besides error and code. */
    errors: Answer[];
    samples: Sample[];
}
export interface Group {
    id: string;
    title: string;
    description: string;
    operations: Operation[];
}

const JSON_TYPE = "application/json";
const PLACES: readonly string[] = ["path", "query", "header"];
const METHODS = ["get", "post", "put", "patch", "delete", "head"];

/** Lines end where the source code wraps them; an empty line is a new paragraph.
 *  The number of an issue is for those who read the code. */
const prose = (text = "") => text.replace(/\s\(#\d+\)/g, "").trim().split(/\n\s*\n/).map((p) => p.replace(/\s*\n\s*/g, " ")).join("\n\n");

/** The definition behind a reference, and what is said next to the reference. */
function resolve(spec: Spec, schema: Schema): Schema {
    const { $ref, allOf, ...own } = schema;
    const parts = [...($ref ? [definition(spec, $ref)] : []), ...(allOf ?? [])].map((s) => resolve(spec, s));
    return Object.assign({}, ...parts, own) as Schema;
}
function definition(spec: Spec, ref: string): Schema {
    const found = spec.definitions[ref.replace("#/definitions/", "")];
    // i18n-ignore: a mistake in the description, which a test of the website reads
    if (!found) throw new Error(`the API description has no ${ref}`);
    return found;
}

/** `open` are the references that this schema is inside of: one that is among them ends here. */
function shape(spec: Spec, schema: Schema, open: string[] = []): Shape {
    const ref = schema.$ref ?? schema.allOf?.[0]?.$ref;
    const s = resolve(spec, schema), nullable = s["x-nullable"] ?? false;
    const inside = ref ? [...open, ref] : open;
    if (s.items) {
        const item = shape(spec, s.items, inside);
        return { ...item, nullable, type: `${item.type}[]` };
    }
    if (typeof s.additionalProperties === "object") {
        const value = shape(spec, s.additionalProperties, inside);
        return { ...value, nullable, type: `map of ${value.type}` };
    }
    const fields = ref && open.includes(ref) ? [] : Object.entries(s.properties ?? {}).map(([name, p]) => ({
        name, required: s.required?.includes(name) ?? false, description: prose(p.description), ...shape(spec, p, inside),
    }));
    return { type: s.type ?? "any", nullable, values: (s.enum ?? []).map(String), fields };
}

const parameter = (spec: Spec, { required = false, "x-example": example, ...p }: SpecParameter & Pick<Parameter, "in">): Parameter => ({
    name: p.name, in: p.in, required, description: prose(p.description), example, ...shape(spec, p),
});

function requestBody(spec: Spec, op: SpecOperation): Body | undefined {
    const body = op.parameters?.find((p) => p.in === "body");
    return body?.schema && { required: body.required ?? false, contentType: op.consumes?.[0] ?? JSON_TYPE, example: op["x-example"], ...shape(spec, body.schema) };
}

function answersOf(spec: Spec, op: SpecOperation): Answer[] {
    return Object.entries(op.responses).map(([status, r]) => ({
        status, description: prose(r.description), ...(r.schema ? shape(spec, r.schema) : { type: "", nullable: false, values: [], fields: [] }),
    }));
}

function callerOf(op: SpecOperation): Operation["caller"] {
    if (!op.security?.length) return "anybody";
    return op["x-session-only"] ? "session" : "token";
}

function producedBy({ produces = [] }: SpecOperation): string[] {
    return produces[0] === JSON_TYPE ? produces : produces.filter((t) => t !== JSON_TYPE);
}

function operation(spec: Spec, method: string, path: string, op: SpecOperation): Operation {
    const answers = answersOf(spec, op);
    const made: Operation = {
        id: op.operationId, method: method.toUpperCase(), path, title: op.summary, description: prose(op.description),
        caller: callerOf(op),
        administrator: op["x-administrator"] ?? false,
        permissions: op["x-permissions"] ?? [],
        parameters: (op.parameters ?? []).filter((p): p is SpecParameter & Pick<Parameter, "in"> => PLACES.includes(p.in)).map((p) => parameter(spec, p)),
        body: requestBody(spec, op),
        produces: producedBy(op),
        answers: answers.filter((a) => a.status < "400"),
        errors: answers.filter((a) => a.status >= "400").map((a) => ({ ...a, fields: a.fields.filter((f) => f.name !== "error" && f.name !== "code") })),
        samples: [],
    };
    made.samples = [{ lang: "curl", source: curl(made) }, ...(op["x-samples"] ?? [])];
    return made;
}

/** The groups with their operations, in the order of the description. Those
 *  that only a page of the web UI needs are left out: docs/api.md promises
 *  nothing about them. */
export function readReference(spec: Spec): Group[] {
    const all = Object.entries(spec.paths).flatMap(([path, methods]) =>
        METHODS.flatMap((method) => { const op = methods[method]; return op && !op["x-web-ui"] ? [{ tag: op.tags[0], op: operation(spec, method, path, op) }] : []; }));
    return (spec.tags ?? []).map((t) => ({
        id: t.name, title: t["x-title"], description: prose(t.description), operations: all.filter((o) => o.tag === t.name).map((o) => o.op),
    })).filter((g) => g.operations.length);
}

/** The variables of docs/api.md that stand for a part of a path. */
export const VARIABLES: Readonly<Record<string, string>> = { pid: "PROJECT", hid: "HOST", agent_id: "AGENT" };

const quoted = (text: string) => `'${text.replaceAll("'", `'\\''`)}'`;
const list = (value: Value | Value[]): Value[] => (Array.isArray(value) ? value : [value]);

/** The request with the values of its examples, for a POSIX shell. */
export function curl(op: Pick<Operation, "method" | "path" | "caller" | "parameters" | "body" | "produces">): string {
    const given = op.parameters.filter((p) => p.example !== undefined);
    const path = op.path.replace(/\{(\w+)\}/g, (_, name: string) =>
        VARIABLES[name] ? `$${VARIABLES[name]}` : encodeURIComponent(String(given.find((p) => p.in === "path" && p.name === name)?.example ?? "")));
    const query = given.filter((p) => p.in === "query").flatMap((p) => list(p.example ?? []).map((v) => `${encodeURIComponent(p.name)}=${encodeURIComponent(String(v))}`)).join("&");
    const lines = [`curl -sS --fail-with-body${op.method === "GET" ? "" : ` -X ${op.method}`} "$SERVER${path}${query && `?${query}`}"`];
    if (op.caller !== "anybody") lines.push(`-H "Authorization: Bearer $TOKEN"`);
    for (const p of given) if (p.in === "header") lines.push(`-H ${quoted(`${p.name}: ${String(p.example)}`)}`);
    if (op.body?.example !== undefined) {
        const short = JSON.stringify(op.body.example);
        lines.push(`-H 'Content-Type: ${JSON_TYPE}'`, `-d ${quoted(short.length > 60 ? JSON.stringify(op.body.example, null, 2) : short)}`);
    } else if (op.body && op.body.contentType !== JSON_TYPE) lines.push(`-H 'Content-Type: ${op.body.contentType}'`, "--data-binary @file");
    if (op.produces[0] && !/json|text|asciicast/.test(op.produces[0])) lines.push("-o answer");
    return lines.join(" \\\n  ");
}
