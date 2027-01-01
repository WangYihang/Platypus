// Downloads of plugins, read once a day from Cloudflare's own figures of this
// website (docs/design/usage-statistics.md, section 8). The download itself does
// not come through here. Nothing happens without the database and the key.
import { SITE } from "./site.config.ts";

// What the Worker uses of D1.
interface Statement {
    bind(...values: (string | number)[]): Statement;
    all<Row>(): Promise<{ results: Row[] }>;
}
export interface Database { prepare(sql: string): Statement; batch(all: Statement[]): Promise<unknown> }
export interface Context { waitUntil(work: Promise<unknown>): void }
export interface CountEnv { DOWNLOADS?: Database; ANALYTICS_ZONE?: string; ANALYTICS_TOKEN?: string }

/** Where the build gets the numbers. */
export const PATH = "/plugins/downloads.json";
/** Fewer say nothing about a plugin, and are not published. */
export const FEWEST = 20;

declare const caches: { default: Pick<Cache, "match" | "put" | "delete"> };
/** Always the same, so that no question after the path makes another copy. */
const COPY = SITE + PATH;

const API = "https://api.cloudflare.com/client/v4/graphql";
const DAY = 24 * 60 * 60 * 1000;
/** Cloudflare has the figures of 31 days. */
const DAYS_BACK = 30;
/** One question for each day. The rest follows the next day. */
const MOST_A_RUN = 10;
const MOST_ROWS = 10_000;
const dayOf = (time: number) => new Date(time).toISOString().slice(0, 10);

// Servers fetch with Go's client and give no name of their own. The build of
// this website calls itself platypus-website, and is so left out.
const queryOf = (zone: string, day: string) => {
    const filter = Object.entries({
        datetime_geq: `${day}T00:00:00Z`,
        datetime_lt: `${dayOf(Date.parse(day) + DAY)}T00:00:00Z`,
        clientRequestHTTPHost: new URL(SITE).hostname,
        clientRequestHTTPMethodName: "GET",
        clientRequestPath_like: "/plugins/%.wasm",
        edgeResponseStatus: 200,
        userAgent_like: "Go-http-client/%",
    }).map(([name, value]) => `${name}: ${JSON.stringify(value)}`).join(", ");
    return `{ viewer { zones(filter: { zoneTag: ${JSON.stringify(zone)} }) { httpRequestsAdaptiveGroups(limit: ${MOST_ROWS}, filter: { ${filter} }) { count avg { sampleInterval } dimensions { clientRequestPath } } } } }`;
};

interface Group { count: number; avg: { sampleInterval: number }; dimensions: { clientRequestPath: string } }
interface Answer { data?: { viewer?: { zones?: { httpRequestsAdaptiveGroups?: Group[] }[] } } | null; errors?: unknown[] | null }

/** The downloads of a day. Its errors name neither the key nor what was answered. */
async function read(day: string, zone: string, token: string) {
    const answer = await fetch(API, {
        method: "POST",
        headers: { authorization: `Bearer ${token}`, "content-type": "application/json" },
        body: JSON.stringify({ query: queryOf(zone, day) }),
        signal: AbortSignal.timeout(30_000),
    }).catch(() => null);
    if (!answer?.ok) throw new Error(`Cloudflare's figures ${answer ? `answered ${answer.status}` : "did not answer"}`);
    const { data, errors } = await answer.json().catch(() => ({})) as Answer;
    const groups = data?.viewer?.zones?.[0]?.httpRequestsAdaptiveGroups;
    // A key without access gets an answer without the zone: that is not a day without downloads.
    if (errors?.length || !Array.isArray(groups)) throw new Error("Cloudflare's figures answered without the numbers");
    if (groups.length >= MOST_ROWS) throw new Error("Cloudflare's figures have more files than one answer holds");
    const rows = groups.flatMap((g) => {
        const [, plugin, version] = /^\/plugins\/([a-z0-9][a-z0-9.-]*)\/([^/]+)\/[^/]+\.wasm$/.exec(g.dimensions.clientRequestPath) ?? [];
        return plugin && version ? [{ plugin, version, n: Math.round(g.count) }] : [];
    });
    return { rows, estimated: groups.some((g) => g.avg.sampleInterval > 1) };
}

/** Reads the days that are over and not read yet, the oldest first. */
export async function count(env: CountEnv, now: number) {
    const { DOWNLOADS: db, ANALYTICS_ZONE: zone, ANALYTICS_TOKEN: token } = env;
    if (!db || !zone || !token) return;
    // It goes into the question, and is easily mixed up with the key.
    if (!/^[0-9a-f]{32}$/.test(zone)) throw new Error("ANALYTICS_ZONE is not the ID of a zone");
    const { results } = await db.prepare("SELECT day FROM days WHERE day >= ?1").bind(dayOf(now - DAYS_BACK * DAY)).all<{ day: string }>();
    const known = new Set(results.map((r) => r.day));
    const missing = Array.from({ length: DAYS_BACK }, (_, i) => dayOf(now - (DAYS_BACK - i) * DAY)).filter((day) => !known.has(day));
    for (const day of missing.slice(0, MOST_A_RUN)) {
        const { rows, estimated } = await read(day, zone, token);
        // One transaction, and the day first: a second run at the same time stores nothing.
        await db.batch([
            db.prepare("INSERT INTO days (day, estimated) VALUES (?1, ?2)").bind(day, Number(estimated)),
            db.prepare(`INSERT INTO downloads (plugin, version, day, n)
                SELECT value ->> 'plugin', value ->> 'version', ?1, SUM(value ->> 'n') FROM json_each(?2) GROUP BY 1, 2`).bind(day, JSON.stringify(rows)),
        ]);
    }
}

/**
 * Drops the copy from before the count. Only in this data centre: a build that
 * asks in another one can get numbers of the day before.
 */
export async function forget(env: CountEnv) {
    if (env.DOWNLOADS) await caches.default.delete(COPY).catch(() => false);
}

/** What is published: since when is counted, and the plugins with enough downloads. */
export interface Downloads { since: string | null; plugins: Record<string, number> }

/**
 * The answer at PATH, or nothing when nobody counts. A good one is kept for an
 * hour, so that many requests do not read the database each time.
 */
export async function totals(env: CountEnv, ctx: Context): Promise<Response | undefined> {
    if (!env.DOWNLOADS) return undefined;
    const db = env.DOWNLOADS;
    try {
        const kept = await caches.default.match(COPY);
        if (kept) return kept;
        const [first] = (await db.prepare("SELECT MIN(day) AS day FROM days").all<{ day: string | null }>()).results;
        const { results } = await db.prepare("SELECT plugin, SUM(n) AS n FROM downloads GROUP BY plugin HAVING SUM(n) >= ?1 ORDER BY plugin").bind(FEWEST).all<{ plugin: string; n: number }>();
        const all: Downloads = { since: first?.day ?? null, plugins: Object.fromEntries(results.map((r) => [r.plugin, r.n])) };
        const fresh = Response.json(all, { headers: { "cache-control": "public, max-age=3600" } });
        ctx.waitUntil(caches.default.put(COPY, fresh.clone()));
        return fresh;
    } catch {
        return new Response("the numbers are not there at the moment\n", { status: 503, headers: { "cache-control": "no-store" } });
    }
}
