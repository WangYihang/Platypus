import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { DatabaseSync } from "node:sqlite";
import { type TestContext, test } from "node:test";
import { type CountEnv, type Database, PATH, count, totals } from "../downloads.ts";
import { read } from "../src/lib/data.ts";
import worker, { daily } from "../worker.ts";
import { chooseDownloads } from "./downloads.ts";

const DAY = 24 * 60 * 60 * 1000, NOW = Date.parse("2027-02-01T19:23:00Z");
const ZONE = "0123456789abcdef0123456789abcdef", KEY = "secret-key", HOOK = "https://hook.example.com/secret-hook";
const FAIL2BAN = "io.github.wangyihang.fail2ban", GPU = "io.github.wangyihang.nvidia-gpu";

/** Node's SQLite with the few methods of D1 that the Worker calls. */
function d1() {
    const sqlite = new DatabaseSync(":memory:");
    sqlite.exec(readFileSync(new URL("../migrations/0001_plugin_downloads.sql", import.meta.url), "utf8"));
    const rows = <Row>(sql: string, ...values: (string | number)[]): Row[] => JSON.parse(JSON.stringify(sqlite.prepare(sql).all(...values)));
    const prepare = (sql: string, values: (string | number)[] = []): ReturnType<Database["prepare"]> => ({
        bind: (...v) => prepare(sql, v),
        all: async <Row>() => ({ results: rows<Row>(sql, ...values) }),
    });
    const batch = async (all: ReturnType<typeof prepare>[]) => {
        sqlite.exec("BEGIN");
        try { for (const s of all) await s.all(); sqlite.exec("COMMIT"); } catch (e) { sqlite.exec("ROLLBACK"); throw e; }
    };
    return { prepare, batch, rows };
}

const group = (path: string, n: number, sampleInterval = 1) => ({ count: n, avg: { sampleInterval }, dimensions: { clientRequestPath: path } });
const answer = (groups: unknown[]) => Response.json({ data: { viewer: { zones: [{ httpRequestsAdaptiveGroups: groups }] } }, errors: null });

/** The cache of one data centre. */
function cache() {
    const kept = new Map<string, Response>();
    Object.assign(globalThis, { caches: { default: {
        match: async (k: string) => kept.get(k)?.clone(),
        put: async (k: string, r: Response) => void kept.set(k, r),
        delete: async (k: string) => kept.delete(k),
    } } });
    return kept;
}
const ctx = { waitUntil: () => {} };

/** Cloudflare, with what it has for a day, and the deploy hook. */
function cloudflare(t: TestContext, figures: (day: string) => Response | Promise<Response>) {
    const days: string[] = [], questions: string[] = [], log: string[] = [];
    let builds = 0;
    t.mock.method(console, "log", (line: string) => void log.push(line));
    t.mock.method(globalThis, "fetch", async (url: string, init: RequestInit) => {
        if (url === HOOK) { builds++; return new Response(); }
        assert.equal(url, "https://api.cloudflare.com/client/v4/graphql");
        assert.equal(new Headers(init.headers).get("authorization"), `Bearer ${KEY}`);
        const { query } = JSON.parse(String(init.body)) as { query: string };
        const day = /datetime_geq: "(\d{4}-\d\d-\d\d)T00:00:00Z"/.exec(query)?.[1];
        assert.ok(day);
        days.push(day);
        questions.push(query);
        return figures(day);
    });
    const db = d1();
    cache();
    const env = { DOWNLOADS: db, ANALYTICS_ZONE: ZONE, ANALYTICS_TOKEN: KEY, DEPLOY_HOOK_URL: HOOK, ASSETS: { fetch: () => Promise.resolve(new Response("page", { status: 404 })) } };
    return { env, db, days, questions, log, builds: () => builds };
}
const json = async (env: CountEnv) => (await totals(env, ctx))?.json();

test("asks for each day that is over, once, and catches up by ten a run", async (t) => {
    const { env, db, days } = cloudflare(t, () => answer([]));
    await count(env, NOW);
    assert.deepEqual([days.length, days[0], days[9]], [10, "2027-01-02", "2027-01-11"]);
    await count(env, NOW);
    await count(env, NOW);
    assert.deepEqual([days.length, days.at(-1), new Set(days).size], [30, "2027-01-31", 30]);
    await count(env, NOW);
    assert.equal(days.length, 30);
    await count(env, NOW + DAY);
    assert.deepEqual([days.length, days.at(-1)], [31, "2027-02-01"]);
    assert.equal(db.rows("SELECT * FROM days").length, 31);
});

test("the question counts only what servers fetch, and asks for no address", async (t) => {
    const { env, questions } = cloudflare(t, () => answer([]));
    await count(env, NOW);
    const [q = ""] = questions;
    for (const part of [`zoneTag: "${ZONE}"`, 'datetime_lt: "2027-01-03T00:00:00Z"', 'clientRequestHTTPHost: "platypus.overflow.host"', 'clientRequestHTTPMethodName: "GET"',
        'clientRequestPath_like: "/plugins/%.wasm"', "edgeResponseStatus: 200", 'userAgent_like: "Go-http-client/%"', "dimensions { clientRequestPath }"]) assert.ok(q.includes(part), part);
    assert.ok(!/client(IP|Country|ASN)/i.test(q));
});

test("the server still fetches plugins without a name of its own", () => {
    assert.ok(!/User-Agent/i.test(read("internal/core/plugin/catalog.go")), "the server has a name now: change userAgent_like in website/downloads.ts");
    assert.match(read("website/scripts/download.ts"), /"User-Agent": "platypus-website"/);
});

test("keeps plugin, version, day and number, and publishes from 20 on", async (t) => {
    const { env, db } = cloudflare(t, (day) => answer(day === "2027-01-02" ? [
        group(`/plugins/${FAIL2BAN}/1.0.0/fail2ban.wasm`, 12), group(`/plugins/${FAIL2BAN}/1.1.0/fail2ban.wasm`, 7), group(`/plugins/${GPU}/1.0.0/gpu.wasm`, 19),
        group("/plugins/x.wasm", 99), group("/plugins/a/b/c/d.wasm", 99), group("/plugins/__proto__/1.0.0/a.wasm", 99),
    ] : day === "2027-01-03" ? [group(`/plugins/${FAIL2BAN}/1.0.0/fail2ban.wasm`, 10, 10)] : []));
    assert.deepEqual(await json(env), { since: null, plugins: {} });
    await daily(env, NOW);
    assert.deepEqual(db.rows("SELECT * FROM downloads ORDER BY day, plugin, version"), [
        { plugin: FAIL2BAN, version: "1.0.0", day: "2027-01-02", n: 12 }, { plugin: FAIL2BAN, version: "1.1.0", day: "2027-01-02", n: 7 },
        { plugin: GPU, version: "1.0.0", day: "2027-01-02", n: 19 }, { plugin: FAIL2BAN, version: "1.0.0", day: "2027-01-03", n: 10 },
    ]);
    assert.deepEqual(db.rows("SELECT day FROM days WHERE estimated = 1"), [{ day: "2027-01-03" }]);
    assert.deepEqual(await json(env), { since: "2027-01-02", plugins: { [FAIL2BAN]: 29 } });
});

test("a fault stores nothing of the day, never stops the build, and names no secret", async (t) => {
    const faults: [string, () => Response | Promise<Response>][] = [
        ["Cloudflare's figures did not answer", () => Promise.reject(new Error(`no way to ${KEY}`))],
        ["Cloudflare's figures answered 403", () => new Response(KEY, { status: 403 })],
        ["Cloudflare's figures answered without the numbers", () => new Response("not JSON")],
        ["Cloudflare's figures answered without the numbers", () => Response.json({ data: null, errors: [{ message: KEY }] })],
        ["Cloudflare's figures answered without the numbers", () => Response.json({ data: { viewer: { zones: [] } }, errors: null })],
        ["Cloudflare's figures have more files than one answer holds", () => answer(Array(10_000).fill(group("/plugins/a/1/a.wasm", 1)))],
    ];
    for (const [message, fault] of faults) await t.test(message, async (t) => {
        let broken = true;
        const { env, db, log, builds } = cloudflare(t, (day) => (broken && day === "2027-01-04" ? fault() : answer([group(`/plugins/${GPU}/1.0.0/gpu.wasm`, 1)])));
        await assert.rejects(daily(env, NOW), { message });
        assert.equal(builds(), 1);
        assert.deepEqual(log, [`downloads of plugins: ${message}`]);
        assert.deepEqual(db.rows("SELECT day FROM days"), [{ day: "2027-01-02" }, { day: "2027-01-03" }]);
        broken = false;
        await daily(env, NOW);
        assert.equal(builds(), 2);
        assert.deepEqual(db.rows("SELECT COUNT(*) AS n FROM downloads WHERE day = '2027-01-04'"), [{ n: 1 }]);
    });
});

test("two runs at the same time count a day once", async (t) => {
    const { env, db } = cloudflare(t, () => answer([group(`/plugins/${GPU}/1.0.0/gpu.wasm`, 3)]));
    await Promise.allSettled([count(env, NOW), count(env, NOW)]);
    await count(env, NOW);
    assert.deepEqual(db.rows("SELECT DISTINCT n FROM downloads"), [{ n: 3 }]);
});

test("without the key or the database nobody counts, and the build starts as today", async (t) => {
    const { env, days, log, builds } = cloudflare(t, () => answer([]));
    for (const without of ["DOWNLOADS", "ANALYTICS_ZONE", "ANALYTICS_TOKEN"]) await daily({ ...env, [without]: undefined }, NOW);
    assert.deepEqual([days.length, log.length, builds()], [0, 0, 3]);
    // The key in the wrong place goes nowhere.
    await assert.rejects(daily({ ...env, ANALYTICS_ZONE: KEY }, NOW), { message: "ANALYTICS_ZONE is not the ID of a zone" });
    assert.deepEqual([days.length, builds()], [0, 4]);
});

test("the numbers have an address only where somebody counts", async (t) => {
    const { env } = cloudflare(t, () => answer([]));
    const ask = (e: typeof env | Omit<typeof env, "DOWNLOADS">, method = "GET") => worker.fetch(new Request(`https://platypus.overflow.host${PATH}`, { method }), e, ctx);
    assert.deepEqual(await (await ask(env)).json(), { since: null, plugins: {} });
    cache();
    const { DOWNLOADS: _, ...none } = env;
    assert.equal((await ask(none)).status, 404);
    assert.equal((await ask(env, "POST")).status, 404);
    assert.equal((await ask({ ...env, DOWNLOADS: { ...env.DOWNLOADS, prepare: () => { throw new Error("gone"); } } })).status, 503);
});

test("keeps a good answer for an hour, whatever is asked after the path, and drops it after the count", async (t) => {
    const { env, db } = cloudflare(t, () => answer([group(`/plugins/${GPU}/1.0.0/gpu.wasm`, 2)]));
    const kept = cache();
    let reads = 0, broken = true;
    const counted = { ...env, DOWNLOADS: { ...db, prepare: (sql: string) => { reads++; if (broken) throw new Error("gone"); return db.prepare(sql); } } };
    const ask = async (search = "") => { const a = await worker.fetch(new Request(`https://platypus.overflow.host${PATH}${search}`), counted, ctx); return [a.status, a.headers.get("cache-control"), a.ok && await a.json()]; };
    assert.deepEqual([await ask(), kept.size], [[503, "no-store", false], 0]); // a fault is not kept
    broken = false;
    const before = [200, "public, max-age=3600", { since: null, plugins: {} }];
    assert.deepEqual(await ask(), before);
    reads = 0;
    for (const search of ["", "?a=1", "?a=2"]) assert.deepEqual(await ask(search), before);
    assert.deepEqual([reads, kept.size], [0, 1]);
    await daily(counted, NOW);
    assert.deepEqual(await ask(), [200, "public, max-age=3600", { since: "2027-01-02", plugins: { [GPU]: 20 } }]);
    // A cache that fails stops neither the count nor the build.
    Object.assign(globalThis, { caches: { default: { delete: () => Promise.reject(new Error("gone")) } } });
    await daily(counted, NOW + DAY);
});

test("the build takes the saved copy when the website does not answer", async (t) => {
    const good = { since: "2027-01-02", plugins: { [GPU]: 20 } };
    const ask = t.mock.method(globalThis, "fetch", async () => Response.json(good));
    assert.deepEqual(await chooseDownloads(), [good, "the website"]);
    for (const bad of [new Response("page", { status: 404 }), new Response("<html>"), Response.json({ since: "soon", plugins: {} }), Response.json({ since: null, plugins: { a: "<b>" } })]) {
        ask.mock.mockImplementation(async () => bad);
        const [all, from] = await chooseDownloads();
        assert.deepEqual(all, JSON.parse(read("website/data/downloads.json")));
        assert.match(from, /^the saved copy/);
    }
});
