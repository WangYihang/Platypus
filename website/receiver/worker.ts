// Receives the usage statistics, one small message a week from each server
// whose administrator agreed, and answers with the totals:
//
//   POST /        a message: it raises the totals of its week, and is not kept
//   GET  /        what is published of the last week that is over
//
// It neither reads nor stores the address that a request came from.
import list from "../../internal/usage/fields.json" with { type: "json" };

// What the Worker uses of Cloudflare's objects.
interface Statement {
    bind(...values: (string | number)[]): Statement;
    first(): Promise<unknown>;
    all<Row>(): Promise<{ results: Row[] }>;
}
export interface Database { prepare(sql: string): Statement; batch(all: Statement[]): Promise<unknown> }
export interface Env { DB: Database; LIMIT: { limit(by: { key: string }): Promise<{ success: boolean }> } }
export interface Context { waitUntil(work: Promise<unknown>): void }
declare const caches: { default: Pick<Cache, "match" | "put"> };

/** A field with its values: one of a list, some of a list, a pattern, or always the same. */
interface Field { name: string; one?: string[]; some?: string[]; pattern?: string; value?: number }
const fields: Field[] = list.fields;
const limits = list.publish;

const MOST_BYTES = 2048;
/** Enough for 35,000 servers, and below what D1 writes for free in a day. */
const MOST_A_DAY = 5000;

const DAY = 24 * 60 * 60 * 1000;
const day = (time: number) => new Date(time).toISOString().slice(0, 10);
/** The Monday of the week, in UTC. */
export const monday = (time: number) => day(time - ((new Date(time).getUTCDay() + 6) % 7) * DAY);

type Message = Record<string, string | number | string[]>;

function allowed({ some, value: only, pattern, one }: Field, value: unknown): boolean {
    if (some) return Array.isArray(value) && new Set(value).size === value.length && value.every((v) => some.includes(v));
    if (only) return value === only;
    return typeof value === "string" && (pattern ? new RegExp(pattern).test(value) : !!one?.includes(value));
}

/** Whether the message has all fields of fields.json, no other, and only values it allows. */
export function valid(message: unknown): message is Message {
    if (typeof message !== "object" || message === null || Array.isArray(message)) return false;
    const values = new Map<string, unknown>(Object.entries(message));
    return values.size === fields.length && fields.every((f) => values.has(f.name) && allowed(f, values.get(f.name)));
}

const answer = (status: number, text?: string) => new Response(text && `${text}\n`, { status, headers: { "cache-control": "no-store" } });

async function receive(request: Request, db: Database, now: number) {
    if (!(Number(request.headers.get("content-length") ?? NaN) <= MOST_BYTES)) return answer(413, "the message is too large, or its size is missing");
    let message: unknown;
    try { message = JSON.parse(await request.text()); } catch { return answer(400, "not JSON"); }
    if (!valid(message)) return answer(400, "not a message of the usage statistics");

    const counted = await db
        .prepare("INSERT INTO days (day, n) VALUES (?1, 1) ON CONFLICT (day) DO UPDATE SET n = n + 1 WHERE n < ?2 RETURNING n")
        .bind(day(now), MOST_A_DAY)
        .first();
    if (!counted) return answer(429, "enough messages for today");
    const add = (field: string, value: string) =>
        db.prepare("INSERT INTO totals (week, field, value, servers) VALUES (?1, ?2, ?3, 1) ON CONFLICT (week, field, value) DO UPDATE SET servers = servers + 1").bind(monday(now), field, value);
    const sent = message;
    // One transaction: all of a message or nothing.
    await db.batch([add("servers", ""), ...fields.filter((f) => !f.value).flatMap((f) => [sent[f.name] ?? []].flat().map((v) => add(f.name, String(v))))]);
    return answer(204);
}

/** What is published of a week: the number of servers, down to tens, or 0 for
 *  fewer than the minimum; and of each field the values with their share. */
export interface Published { week: string; servers: number; fields: Record<string, [value: string, percent: number][]> }

const roundTo = (step: number, n: number) => Math.round(n / step) * step;

export async function published(db: Database, now: number): Promise<Published> {
    const week = monday(now - 7 * DAY);
    const { results } = await db.prepare("SELECT field, value, servers FROM totals WHERE week = ?1").bind(week).all<{ field: string; value: string; servers: number }>();
    const all = results.find((r) => r.field === "servers")?.servers ?? 0;
    const out: Published = { week, servers: 0, fields: {} };
    if (all < limits.servers) return out;
    out.servers = Math.floor(all / limits.round_servers_to) * limits.round_servers_to;
    for (const { name, some } of fields) {
        const rows = results.filter((r) => r.field === name).sort((a, b) => b.servers - a.servers || (a.value < b.value ? -1 : 1));
        let shown = rows.filter((r) => r.servers >= limits.servers_with_value);
        // Of several values the sum of the rare ones would say nothing, so they are left out.
        if (!some) {
            shown = shown.filter((r) => r.value !== "other");
            let other = all - shown.reduce((n, r) => n + r.servers, 0);
            // Too few to hide among each other: the next one joins them.
            while (other > 0 && other < limits.servers_with_value) other += shown.pop()?.servers ?? limits.servers_with_value;
            if (other > 0 && shown.length) shown.push({ field: name, value: "other", servers: other });
        }
        if (shown.length) out.fields[name] = shown.map((r) => [r.value, roundTo(limits.round_share_to, (100 * r.servers) / all)]);
    }
    return out;
}

/** From the cache if it is not older than an hour: the free plan has a limit of rows read a day. */
async function totals(request: Request, env: Env, ctx: Context, now: number) {
    const key = new URL("/", request.url).href;
    const cached = await caches.default.match(key);
    if (cached) return cached;
    const fresh = Response.json(await published(env.DB, now), { headers: { "cache-control": "public, max-age=3600" } });
    ctx.waitUntil(caches.default.put(key, fresh.clone()));
    return fresh;
}

async function route(request: Request, env: Env, ctx: Context, now: number) {
    const { pathname, search } = new URL(request.url);
    const { method } = request;
    if (pathname !== "/" || search) return answer(404, "not found");
    if (method !== "POST" && method !== "GET") return answer(405, "POST or GET");
    // One limit for all, by what is asked, so that no address is needed.
    if (!(await env.LIMIT.limit({ key: method })).success) return answer(429, "too many requests");
    return method === "GET" ? totals(request, env, ctx, now) : receive(request, env.DB, now);
}

export default { fetch: (request: Request, env: Env, ctx: Context) => route(request, env, ctx, Date.now()) };
