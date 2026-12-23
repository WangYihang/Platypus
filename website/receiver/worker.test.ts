import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { DatabaseSync } from "node:sqlite";
import { type TestContext, test } from "node:test";
import list from "../../internal/usage/fields.json" with { type: "json" };
import worker, { type Database, daily, monday, published, valid } from "./worker.ts";

const DAY = 24 * 60 * 60 * 1000;
const URL_ = "https://example.org/api/usage";
const id = (n: number) => n.toString(16).padStart(32, "0");
const document = (n: number, more: Record<string, unknown> = {}) => ({
    format: 1, id: id(n), version: "2.1.0", system: "linux/amd64", database: "sqlite", hosts: "1-10",
    agent_systems: ["linux/amd64"], oldest_agent: "2.0.0", features: ["alerts"], ...more,
});

/** Node's SQLite with the few methods of D1 that the Worker calls. */
function d1() {
    const sqlite = new DatabaseSync(":memory:");
    sqlite.exec(readFileSync(new URL("./migrations/0001_tables.sql", import.meta.url), "utf8"));
    const rows = <Row = Record<string, string | number>>(sql: string, ...values: (string | number)[]): Row[] => JSON.parse(JSON.stringify(sqlite.prepare(sql).all(...values)));
    const prepare = (sql: string, values: (string | number)[] = []): ReturnType<Database["prepare"]> => ({
        bind: (...v) => prepare(sql, v),
        first: async () => sqlite.prepare(sql).get(...values) ?? null,
        all: async <Row>() => ({ results: rows<Row>(sql, ...values) }),
        run: async () => void sqlite.prepare(sql).run(...values),
    });
    return {
        prepare,
        batch: async (all: ReturnType<typeof prepare>[]) => { for (const s of all) await s.run(); },
        rows,
    };
}

function receiver(t: TestContext, start = "2027-01-04T12:00:00Z") {
    t.mock.timers.enable({ apis: ["Date"], now: Date.parse(start) });
    const kept = new Map<string, Response>();
    Object.assign(globalThis, { caches: { default: { match: async (k: string) => kept.get(k)?.clone(), put: async (k: string, r: Response) => void kept.set(k, r) } } });
    const asked: string[] = [];
    const env = { DB: d1(), allow: true, asked, LIMIT: { limit: async (q: { key: string }) => (asked.push(q.key), { success: env.allow }) } };
    const ask = (method: string, path = "", body?: string, headers: Record<string, string> = {}) =>
        worker.fetch(new Request(URL_ + path, { method, body, headers: body === undefined ? headers : { "content-length": String(Buffer.byteLength(body)), ...headers } }), env, { waitUntil() {} });
    return {
        env, db: env.DB, ask,
        send: (doc: unknown) => ask("POST", "", JSON.stringify(doc)),
        later: async (days: number) => { t.mock.timers.tick(days * DAY); await daily(env.DB, Date.now()); },
    };
}

test("a week starts on Monday, in UTC", () => {
    assert.equal(monday(Date.parse("2027-01-04T00:00:00Z")), "2027-01-04");
    assert.equal(monday(Date.parse("2027-01-10T23:59:59Z")), "2027-01-04");
    assert.equal(monday(Date.parse("2027-01-01T12:00:00Z")), "2026-12-28");
});

test("only documents of the list are valid", () => {
    assert.ok(valid(document(1)));
    assert.ok(valid(document(1, { agent_systems: [], features: [], oldest_agent: "none", version: "2.1.0-rc.1" })));
    for (const bad of [null, [], "x", {}, document(1, { hostname: "x" }), document(1, { id: "x" }), document(1, { id: undefined }),
        document(1, { version: "2.1.0-acme" }), document(1, { version: "2.1.0\n" }), document(1, { hosts: "7" }), document(1, { hosts: 7 }),
        document(1, { format: 2 }), document(1, { system: "Linux" }), document(1, { features: "alerts" }), document(1, { features: ["x"] }),
        document(1, { features: ["mcp", "mcp"] }), document(1, { agent_systems: null })]) assert.ok(!valid(bad), JSON.stringify(bad));
});

test("a second document of a week replaces the first", async (t) => {
    const { send, db, later } = receiver(t);
    assert.equal((await send(document(1))).status, 204);
    await later(3);
    assert.equal((await send(document(1, { hosts: "11-50" }))).status, 204);
    assert.deepEqual(db.rows("SELECT week, id, document ->> 'hosts' AS hosts FROM documents"), [{ week: "2027-01-04", id: id(1), hosts: "11-50" }]);
    await later(4);
    await send(document(1));
    assert.equal(db.rows("SELECT * FROM documents").length, 2);
});

test("nothing but the document is stored or used", async (t) => {
    const { ask, db, env } = receiver(t);
    await ask("POST", "", JSON.stringify(document(1)), { "cf-connecting-ip": "203.0.113.7", "user-agent": "secret" });
    assert.ok(!/203\.0|secret/.test(JSON.stringify([db.rows("SELECT * FROM documents"), db.rows("SELECT * FROM days")])));
    assert.deepEqual(env.asked, ["POST"]);
});

test("refuses what is too large, wrong, too much or somewhere else", async (t) => {
    const { ask, send, db, env } = receiver(t);
    assert.equal((await ask("POST", "", "x".repeat(4097))).status, 413);
    assert.equal((await ask("POST", "", JSON.stringify(document(1)), { "content-length": "unknown" })).status, 413);
    assert.equal((await ask("POST", "", "{")).status, 400);
    assert.equal((await send(document(1, { note: "x" }))).status, 400);
    assert.equal((await ask("DELETE", "", '{"id":"x"}')).status, 400);
    assert.equal((await ask("DELETE", "", "null")).status, 400);
    assert.equal((await ask("DELETE")).status, 413);
    assert.equal((await ask("DELETE", `/${id(1)}`)).status, 404);
    assert.equal((await ask("PUT", "", "x")).status, 405);
    assert.equal((await ask("GET", "/x")).status, 404);
    assert.equal(db.rows("SELECT * FROM documents").length, 0);
    env.allow = false;
    assert.equal((await send(document(1))).status, 429);
});

test("takes a limited number of documents a day", async (t) => {
    const { send, db, later } = receiver(t);
    await db.prepare("INSERT INTO days VALUES ('2027-01-04', 999)").run();
    assert.equal((await send(document(1))).status, 204);
    assert.equal((await send(document(2))).status, 429);
    await later(1);
    assert.equal((await send(document(2))).status, 204);
});

test("deletes every document of a number, and no other", async (t) => {
    const { ask, send, db, later } = receiver(t);
    await send(document(1));
    await send(document(2));
    await later(7);
    await send(document(1));
    assert.equal((await ask("DELETE", "", JSON.stringify({ id: id(1) }))).status, 204);
    assert.deepEqual(db.rows("SELECT id FROM documents"), [{ id: id(2) }]);
    assert.equal((await ask("DELETE", "", JSON.stringify({ id: id(1) }))).status, 204);
});

test("totals: a week once it is over, with those who stayed", async (t) => {
    const { send, db, later } = receiver(t);
    for (let n = 1; n <= 24; n++) await send(document(n, n <= 3 ? { hosts: "more", version: "1.9.0", features: ["mcp", "mesh"] } : {}));
    assert.deepEqual(await published(db, Date.now()), []);
    await later(1);
    assert.equal(db.rows("SELECT * FROM totals").length, 0, "the week is not over");
    await later(27);
    for (let n = 1; n <= 21; n++) await send(document(n));
    await later(7);
    await later(1);

    const [first, second, ...rest] = await published(db, Date.now());
    assert.equal(rest.length, 0);
    assert.ok(first && second);
    assert.equal(first.week, "2027-01-04");
    assert.equal(first.servers, 24);
    assert.deepEqual(first.fields.version, { "2.1.0": 21, other: 3 });
    assert.deepEqual(first.fields.hosts, { "1-10": 21, other: 3 });
    assert.deepEqual(first.fields.features, { alerts: 21 });
    assert.ok(!("stayed_4" in first));
    assert.deepEqual([second.week, second.servers, second.stayed_4, "stayed_8" in second], ["2027-02-01", 21, 21, false]);
    assert.ok(!JSON.stringify(db.rows("SELECT * FROM totals")).includes(id(1)));
});

test("fewer than 20 servers are not published", async (t) => {
    const { ask, send, db, later } = receiver(t);
    for (let n = 1; n <= 19; n++) await send(document(n));
    await later(7);
    assert.equal(db.rows("SELECT servers FROM totals WHERE field = 'servers'")[0]?.servers, 19);
    const answer = await ask("GET");
    assert.equal(answer.status, 200);
    assert.deepEqual(await answer.json(), { weeks: [] });
});

test("a document is kept for as long as said, a total stays", async (t) => {
    const { send, db, later } = receiver(t, "2027-01-04T00:00:00Z");
    await send(document(1));
    await later(list.keep_days - 1);
    assert.equal(db.rows("SELECT * FROM documents").length, 1);
    await later(1);
    assert.equal(db.rows("SELECT * FROM documents").length, 0);
    assert.equal(db.rows("SELECT * FROM days").length, 0);
    assert.equal(db.rows("SELECT * FROM totals WHERE field = 'servers'").length, 1);
});

test("old documents go even if counting fails", async (t) => {
    const { send, db } = receiver(t);
    await send(document(1));
    t.mock.timers.tick(list.keep_days * DAY);
    await send(document(2));
    t.mock.timers.tick(7 * DAY);
    db.rows("DROP TABLE totals");
    await assert.rejects(daily(db, Date.now()));
    assert.deepEqual(db.rows("SELECT id FROM documents"), [{ id: id(2) }]);
});
