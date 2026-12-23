// Receives the usage statistics, one small document a week from each server
// that shares them, and answers with the totals:
//
//   POST   /api/usage        a document
//   DELETE /api/usage        every document with the number in {"id": "…"}
//   GET    /api/usage        the totals of the last 52 weeks
//
// It neither reads nor stores the address a request came from.
import list from "../../internal/usage/fields.json" with { type: "json" };
import type { UsageWeek } from "../src/lib/data.ts";
import { inside } from "../src/lib/util.ts";

// What the Worker uses of Cloudflare's objects.
interface Statement {
    bind(...values: (string | number)[]): Statement;
    first(): Promise<unknown>;
    all<Row>(): Promise<{ results: Row[] }>;
    run(): Promise<unknown>;
}
export interface Database { prepare(sql: string): Statement; batch(all: Statement[]): Promise<unknown> }
export interface Env { DB: Database; LIMIT: { limit(by: { key: string }): Promise<{ success: boolean }> } }
export interface Context { waitUntil(work: Promise<unknown>): void }
declare const caches: { default: Pick<Cache, "match" | "put"> };

/** A field with its values: one of a list, some of a list, a pattern, or always the same. */
interface Field { name: string; one?: string | string[]; some?: string | string[]; pattern?: string; value?: number }
const fields: Field[] = list.fields;

const PATH = "/api/usage";
const MOST_BYTES = 4096;
const MOST_A_DAY = 1000;
/** Totals of fewer servers are not published. */
const FEWEST_SERVERS = 20;
/** Neither are values that fewer servers have. */
const FEWEST_WITH_VALUE = 5;

const DAY = 24 * 60 * 60 * 1000;
const day = (time: number) => new Date(time).toISOString().slice(0, 10);
/** The Monday of the week, in UTC. */
export const monday = (time: number) => day(time - ((new Date(time).getUTCDay() + 6) % 7) * DAY);
const weeksBefore = (week: string, n: number) => day(Date.parse(week) - n * 7 * DAY);

const words = (allowed: string | string[] = []) => (typeof allowed === "string" ? list.systems : allowed);

function allowed(field: Field, value: unknown): boolean {
    if (field.some) return Array.isArray(value) && new Set(value).size === value.length && value.every((v) => words(field.some).includes(v));
    if (field.value) return value === field.value;
    if (typeof value !== "string") return false;
    return field.pattern ? new RegExp(field.pattern).test(value) : words(field.one).includes(value);
}

/** Whether the document has all fields of fields.json, no other, and only
 *  values it allows. */
export function valid(doc: unknown): doc is { id: string } {
    if (typeof doc !== "object" || doc === null || Array.isArray(doc)) return false;
    return Object.keys(doc).length === fields.length && fields.every((f) => allowed(f, inside(doc, f.name)));
}

const answer = (status: number, text = "") => new Response(status === 204 ? null : `${text}\n`, { status });

/** What was sent as JSON, or the answer that refuses it. */
async function sent(request: Request): Promise<unknown> {
    if (!(Number(request.headers.get("content-length") ?? NaN) <= MOST_BYTES)) return answer(413, "the document is too large, or its size is missing");
    try {
        return JSON.parse(await request.text());
    } catch {
        return answer(400, "not JSON");
    }
}

async function receive(doc: unknown, db: Database, now: number) {
    if (!valid(doc)) return answer(400, "not a document of the usage statistics");
    const { id, ...rest } = doc;

    const counted = await db
        .prepare("INSERT INTO days (day, n) VALUES (?1, 1) ON CONFLICT (day) DO UPDATE SET n = n + 1 WHERE n < ?2 RETURNING n")
        .bind(day(now), MOST_A_DAY)
        .first();
    if (!counted) return answer(429, "enough documents for today");
    await db
        .prepare("INSERT INTO documents (week, id, document) VALUES (?1, ?2, ?3) ON CONFLICT (week, id) DO UPDATE SET document = excluded.document")
        .bind(monday(now), id, JSON.stringify({ ...rest, format: undefined }))
        .run();
    return answer(204);
}

/** The number is not in the address, which Cloudflare's analytics show next to the IP address. */
async function remove(doc: unknown, db: Database) {
    const id = inside(doc, "id");
    if (typeof id !== "string" || !fields.some((f) => f.name === "id" && allowed(f, id))) return answer(400, "not a number of a server");
    await db.prepare("DELETE FROM documents WHERE id = ?1").bind(id).run();
    return answer(204);
}

/** The totals as they are published: weeks with enough servers, and in them
 *  only values that enough servers have. */
export async function published(db: Database, now: number): Promise<UsageWeek[]> {
    const { results } = await db
        .prepare("SELECT week, field, value, servers FROM totals WHERE week >= ?1 ORDER BY week, field, servers DESC, value")
        .bind(weeksBefore(monday(now), 52))
        .all<{ week: string; field: string; value: string; servers: number }>();
    const weeks = new Map<string, UsageWeek>();
    for (const { week, field, value, servers } of results) {
        const w = weeks.get(week) ?? { week, servers: 0, fields: {} };
        weeks.set(week, w);
        const known = fields.find((f) => f.name === field);
        if (!known) {
            if (field === "servers" || field === "stayed_4" || field === "stayed_8") w[field] = servers;
            continue;
        }
        // Of a list a server has several values, so that the sum of the rare ones says nothing.
        const rare = servers < FEWEST_WITH_VALUE;
        if (rare && known.some) continue;
        const counts = (w.fields[field] ??= {}), name = rare ? "other" : value;
        counts[name] = (counts[name] ?? 0) + servers;
    }
    // Those who stayed are a part of the servers of an earlier week.
    const enough = (week: string) => (weeks.get(week)?.servers ?? 0) >= FEWEST_SERVERS;
    for (const w of weeks.values()) {
        for (const n of [4, 8] as const) if (!enough(weeksBefore(w.week, n))) delete w[`stayed_${n}`];
    }
    return [...weeks.values()].filter((w) => enough(w.week));
}

/** Deletes what is old, and makes the totals of the weeks that are over. */
export async function daily(db: Database, now: number) {
    // First, so that it is done even if counting fails. Counted from the Monday
    // of the week, so that no document is kept for longer than said.
    const old = day(now - list.keep_days * DAY);
    await db.batch([
        db.prepare("DELETE FROM documents WHERE week <= ?1").bind(old),
        db.prepare("DELETE FROM days WHERE day <= ?1").bind(old),
    ]);
    const { results } = await db
        .prepare("SELECT DISTINCT week FROM documents WHERE week < ?1 AND week NOT IN (SELECT week FROM totals WHERE field = 'servers')")
        .bind(monday(now))
        .all<{ week: string }>();
    for (const { week } of results) {
        const total = (sql: string, ...values: string[]) => db.prepare(`INSERT INTO totals (week, field, value, servers) ${sql}`).bind(week, ...values);
        const stayed = (n: number) =>
            total("SELECT ?1, ?2, '', COUNT(*) FROM documents WHERE week = ?1 AND id IN (SELECT id FROM documents WHERE week = ?3)", `stayed_${n}`, weeksBefore(week, n));
        // One transaction: all of a week or nothing.
        await db.batch([
            total("SELECT ?1, 'servers', '', COUNT(*) FROM documents WHERE week = ?1"),
            total(`SELECT ?1, field.key, value.value, COUNT(*) FROM documents, json_each(document) AS field,
                json_each(CASE field.type WHEN 'array' THEN field.value ELSE json_array(field.value) END) AS value
                WHERE week = ?1 GROUP BY 2, 3`),
            stayed(4),
            stayed(8),
        ]);
    }
}

/** The published totals, from the cache if they are not older than an hour:
 *  the free plan has a limit of rows read a day. */
async function totals(request: Request, env: Env, ctx: Context, now: number) {
    const key = new URL(PATH, request.url).href;
    const cached = await caches.default.match(key);
    if (cached) return cached;
    const fresh = Response.json({ weeks: await published(env.DB, now) }, { headers: { "cache-control": "public, max-age=3600" } });
    ctx.waitUntil(caches.default.put(key, fresh.clone()));
    return fresh;
}

async function route(request: Request, env: Env, ctx: Context, now: number) {
    const { pathname } = new URL(request.url);
    const { method } = request;
    if (pathname !== PATH) return answer(404, "not found");
    // One limit for all, by what is asked, so that no address is needed.
    if (!(await env.LIMIT.limit({ key: method })).success) return answer(429, "too many requests");
    if (method === "GET") return totals(request, env, ctx, now);
    if (method !== "POST" && method !== "DELETE") return answer(405, "POST, DELETE or GET");
    const doc = await sent(request);
    if (doc instanceof Response) return doc;
    return method === "POST" ? receive(doc, env.DB, now) : remove(doc, env.DB);
}

export default {
    fetch: (request: Request, env: Env, ctx: Context) => route(request, env, ctx, Date.now()),
    scheduled: (_event: unknown, env: Env) => daily(env.DB, Date.now()),
};
