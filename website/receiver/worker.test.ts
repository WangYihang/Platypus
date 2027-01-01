import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { DatabaseSync } from "node:sqlite";
import { type TestContext, test } from "node:test";
import list from "../../internal/usage/fields.json" with { type: "json" };
import { report } from "./usage.ts";
import worker, { type Database, monday, published, valid } from "./worker.ts";

const DAY = 24 * 60 * 60 * 1000;
const text = (file: string) => readFileSync(new URL(file, import.meta.url), "utf8");
const message = (more: Record<string, unknown> = {}) => ({
    format: 1, version: "2.15.0", system: "linux/amd64", database: "sqlite", hosts: "1-10", host_systems: ["linux"], age: "1-6 months", features: ["alerts"], ...more,
});

/** Node's SQLite with the few methods of D1 that the Worker calls. */
function d1() {
    const sqlite = new DatabaseSync(":memory:");
    sqlite.exec(text("./migrations/0001_tables.sql"));
    const rows = <Row = Record<string, string | number>>(sql: string, ...values: (string | number)[]): Row[] => JSON.parse(JSON.stringify(sqlite.prepare(sql).all(...values)));
    const prepare = (sql: string, values: (string | number)[] = []): ReturnType<Database["prepare"]> => ({
        bind: (...v) => prepare(sql, v),
        first: async () => sqlite.prepare(sql).get(...values) ?? null,
        all: async <Row>() => ({ results: rows<Row>(sql, ...values) }),
    });
    return { prepare, batch: async (all: ReturnType<typeof prepare>[]) => { for (const s of all) await s.all(); }, rows };
}

function receiver(t: TestContext, start = "2027-01-04T12:00:00Z") {
    t.mock.timers.enable({ apis: ["Date"], now: Date.parse(start) });
    const kept = new Map<string, Response>();
    Object.assign(globalThis, { caches: { default: { match: async (k: string) => kept.get(k)?.clone(), put: async (k: string, r: Response) => void kept.set(k, r) } } });
    const asked: string[] = [];
    const env = { DB: d1(), allow: true, asked, LIMIT: { limit: async (q: { key: string }) => (asked.push(q.key), { success: env.allow }) } };
    const ask = (method: string, path = "/", body?: string, headers: Record<string, string> = {}) =>
        worker.fetch(new Request("https://usage.example.com" + path, { method, body, headers: body === undefined ? headers : { "content-length": String(Buffer.byteLength(body)), ...headers } }), env, { waitUntil() {} });
    const send = (m: unknown) => ask("POST", "/", JSON.stringify(m));
    return {
        env, db: env.DB, ask, send,
        many: async (n: number, more?: Record<string, unknown>) => { for (let i = 0; i < n; i++) assert.equal((await send(message(more))).status, 204); },
        /** What is published a week later. */
        weekLater: () => published(env.DB, Date.now() + 7 * DAY),
        later: (days: number) => { t.mock.timers.tick(days * DAY); kept.clear(); },
    };
}

test("a week starts on Monday, in UTC", () => {
    assert.equal(monday(Date.parse("2027-01-04T00:00:00Z")), "2027-01-04");
    assert.equal(monday(Date.parse("2027-01-10T23:59:59Z")), "2027-01-04");
    assert.equal(monday(Date.parse("2027-01-01T12:00:00Z")), "2026-12-28");
});

test("only messages of the list are valid", () => {
    assert.ok(valid(message()));
    assert.ok(valid(message({ host_systems: [], features: list.fields.find((f) => f.name === "features")?.some, version: "other" })));
    for (const bad of [null, [], "x", {}, message({ hostname: "x" }), message({ version: undefined }), message({ id: "0".repeat(32) }),
        message({ version: "2.1.0-acme" }), message({ version: "2.1.0\n" }), message({ hosts: "7" }), message({ hosts: 7 }), message({ format: 2 }), message({ format: "1" }),
        message({ system: "Linux" }), message({ features: "alerts" }), message({ features: ["x"] }), message({ features: ["mcp", "mcp"] }), message({ host_systems: null }),
        Object.fromEntries(Object.entries(message()).slice(1))]) assert.ok(!valid(bad), JSON.stringify(bad));
});

test("a message raises the totals, and nothing else of it or of the request is kept", async (t) => {
    const { db, ask, send } = receiver(t);
    const from = { "cf-connecting-ip": "192.0.2.77", "x-forwarded-for": "192.0.2.77", "user-agent": "Someone/1" };
    const first = await ask("POST", "/", JSON.stringify(message()), from);
    assert.equal(first.status, 204);
    assert.equal(await first.text(), "");
    await send(message({ hosts: "11-50", features: ["alerts", "mcp"] }));
    assert.deepEqual(db.rows("SELECT field, value, servers FROM totals WHERE week = '2027-01-04'"), [
        { field: "age", value: "1-6 months", servers: 2 }, { field: "database", value: "sqlite", servers: 2 },
        { field: "features", value: "alerts", servers: 2 }, { field: "features", value: "mcp", servers: 1 },
        { field: "host_systems", value: "linux", servers: 2 }, { field: "hosts", value: "1-10", servers: 1 }, { field: "hosts", value: "11-50", servers: 1 },
        { field: "servers", value: "", servers: 2 }, { field: "system", value: "linux/amd64", servers: 2 }, { field: "version", value: "2.15.0", servers: 2 },
    ]);
    const tables = db.rows<{ name: string }>("SELECT name FROM sqlite_schema WHERE type = 'table'").map((r) => r.name);
    assert.deepEqual(tables.sort(), ["days", "totals"]);
    assert.ok(!/192\.0|Someone/.test(JSON.stringify(tables.map((name) => db.rows(`SELECT * FROM ${name}`)))));
});

test("the largest message writes at most the 18 rows that the design counts with", async (t) => {
    const { db, send } = receiver(t);
    const all = (name: string) => list.fields.find((f) => f.name === name)?.some;
    const largest = message({ host_systems: all("host_systems"), features: all("features") });
    assert.ok(JSON.stringify(largest).length < 2048);
    assert.equal((await send(largest)).status, 204);
    assert.equal(db.rows("SELECT * FROM totals").length + db.rows("SELECT * FROM days").length, 18);
});

test("refuses everything else, and keeps nothing of it", async (t) => {
    const { env, db, ask, send } = receiver(t);
    assert.equal((await ask("POST", "/", "x".repeat(2049))).status, 413);
    assert.equal((await ask("POST", "/", JSON.stringify(message()), { "content-length": "unknown" })).status, 413);
    assert.equal((await ask("POST")).status, 413);
    assert.equal((await ask("POST", "/", "{")).status, 400);
    assert.equal((await send(message({ note: "x" }))).status, 400);
    assert.equal((await send([message()])).status, 400);
    for (const method of ["PUT", "DELETE", "HEAD", "OPTIONS"]) assert.equal((await ask(method)).status, 405, method);
    for (const path of ["/x", "/api/usage", "/?id=1", "//"]) assert.equal((await ask("GET", path)).status, 404, path);
    env.allow = false;
    assert.equal((await send(message())).status, 429);
    assert.deepEqual([...db.rows("SELECT * FROM totals"), ...db.rows("SELECT * FROM days")], []);
});

test("limits by what is asked and not by who asks", async (t) => {
    const { env, ask, send } = receiver(t);
    await send(message());
    await ask("GET", "/", undefined, { "cf-connecting-ip": "192.0.2.77" });
    assert.deepEqual(env.asked, ["POST", "GET"]);
});

test("takes a limited number of messages a day", async (t) => {
    const { send, db, later } = receiver(t);
    await db.prepare("INSERT INTO days VALUES ('2027-01-04', 4999)").first();
    assert.equal((await send(message())).status, 204);
    assert.equal((await send(message())).status, 429);
    assert.deepEqual(db.rows("SELECT servers FROM totals WHERE field = 'servers'"), [{ servers: 1 }]);
    later(1);
    assert.equal((await send(message())).status, 204);
});

test("publishes nothing of a week with fewer than 20 servers, and does not say how many", async (t) => {
    const { many, weekLater } = receiver(t);
    await many(19);
    assert.deepEqual(await weekLater(), { week: "2027-01-04", servers: 0, fields: {} });
    await many(1);
    assert.equal((await weekLater()).servers, 20);
});

test("publishes only a week that is over, and the last one", async (t) => {
    const { many, ask, later } = receiver(t);
    const shown = async () => (await ask("GET")).json() as Promise<{ week: string; servers: number }>;
    await many(20);
    assert.deepEqual(await shown(), { week: "2026-12-28", servers: 0, fields: {} });
    later(7);
    assert.equal((await shown()).servers, 20);
    later(7);
    assert.deepEqual(await shown(), { week: "2027-01-11", servers: 0, fields: {} });
});

test("rounds, and hides what fewer than 5 servers have", async (t) => {
    const { many, weekLater } = receiver(t);
    await many(22, { version: "2.15.0", host_systems: ["linux", "windows"], features: ["alerts"] });
    await many(8, { version: "2.14.0", database: "postgres", features: [] });
    await many(4, { version: "2.13.0", features: ["mcp"], system: "windows/arm64" });
    await many(3, { version: "2.12.0", features: ["mcp", "relay"] });
    const { servers, fields } = await weekLater();
    assert.equal(servers, 30);
    assert.deepEqual(fields.version, [["2.15.0", 60], ["2.14.0", 20], ["other", 20]]);
    assert.deepEqual(fields.host_systems, [["linux", 100], ["windows", 60]]);
    // relay has 3 servers, and is not mentioned.
    assert.deepEqual(fields.features, [["alerts", 60], ["mcp", 20]]);
    // windows/arm64 has 4: linux/amd64 joins them, and nothing is left to say.
    assert.equal(fields.system, undefined);
    assert.deepEqual(fields.database, [["sqlite", 80], ["postgres", 20]]);
    assert.ok(!JSON.stringify(fields).includes("relay") && !JSON.stringify(fields).includes("2.13.0"));
});

test("a rare value cannot be worked out from the others", async (t) => {
    const { many, weekLater } = receiver(t);
    await many(15, { version: "2.15.0" });
    await many(6, { version: "2.14.0" });
    await many(1, { version: "2.13.0" });
    assert.deepEqual((await weekLater()).fields.version, [["2.15.0", 70], ["other", 30]]);
});

test("answers with the totals from the cache", async (t) => {
    const { many, ask, db } = receiver(t);
    await many(1);
    const first = await ask("GET");
    assert.equal(first.headers.get("cache-control"), "public, max-age=3600");
    assert.equal(first.headers.get("content-type"), "application/json");
    db.prepare = () => assert.fail("asked the database again");
    assert.deepEqual(await (await ask("GET")).json(), await first.json());
});

test("prints the totals for the owner, the newest week first", () => {
    const row = (week: string, field: string, value: string, servers: number) => ({ week, field, value, servers });
    assert.equal(
        report([row("2026-12-28", "servers", "", 1), row("2027-01-04", "database", "sqlite", 2), row("2027-01-04", "servers", "", 12), row("2027-01-04", "database", "postgres", 10)]),
        "Week of 2027-01-04\n  servers\n        12  all\n  database\n        10  postgres\n         2  sqlite\n\nWeek of 2026-12-28\n  servers\n         1  all",
    );
    assert.equal(report([]), "No messages in these weeks.");
});

test("the address of a release is that of the Worker, or there is none", () => {
    const pattern = /"pattern": "([^"]+)"/.exec(text("./wrangler.jsonc"))?.[1];
    const address = /^USAGE_ADDRESS="(.*)"$/m.exec(text("../../scripts/release.sh"))?.[1];
    assert.ok(pattern);
    assert.ok(address === "" || address === `https://${pattern}`, `USAGE_ADDRESS is ${address}`);
});
