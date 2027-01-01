import assert from "node:assert/strict";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import { test } from "node:test";
import { read } from "../src/lib/data.ts";
import { inUse, readUsageFields, usageAddress, valuesOf } from "../src/lib/usage.ts";
import { fileOf } from "./texts.ts";
import { askTotals } from "./usage.ts";

test("takes only totals, and nothing when the receiver fails", async (t) => {
    t.mock.method(console, "log", () => {});
    let status = 200, body: unknown;
    const server = createServer((_, a) => a.writeHead(status, { location: "/x" }).end(JSON.stringify(body)));
    await new Promise<void>((done) => { server.listen(0, "127.0.0.1", done); });
    const address = `http://127.0.0.1:${(server.address() as AddressInfo).port}/`;
    const good = { week: "2027-01-04", servers: 30, fields: { database: [["sqlite", 80], ["postgres", 20]] } };
    body = good;
    assert.deepEqual(await askTotals(address), good);
    body = { week: "2027-01-04", servers: 0, fields: {} };
    assert.deepEqual(await askTotals(address), body);
    for (const bad of [null, {}, { ...good, week: "soon" }, { ...good, servers: -1 }, { ...good, fields: { database: { sqlite: 80 } } }, { ...good, fields: { database: [["sqlite", 800]] } }, { ...good, fields: { database: [["sqlite", "<b>"]] } }]) {
        body = bad;
        assert.equal(await askTotals(address), null, JSON.stringify(bad));
    }
    body = good;
    for (status of [302, 429, 500]) assert.equal(await askTotals(address), null, String(status));
    server.closeAllConnections();
    await new Promise((done) => { server.close(done); });
    assert.equal(await askTotals(address), null);
});

test("asks nobody as long as releases have no address", async (t) => {
    const ask = t.mock.method(globalThis, "fetch");
    assert.equal(usageAddress('A=1\nUSAGE_ADDRESS=""\n'), "");
    assert.equal(usageAddress('USAGE_ADDRESS="https://usage.example.com"\n'), "https://usage.example.com");
    assert.equal(await askTotals(""), null);
    assert.equal(ask.mock.callCount(), 0);
});

test("every field has values to show", () => {
    for (const f of readUsageFields().fields) assert.ok(valuesOf(f).length > 0 && !valuesOf(f).includes("undefined"), f.name);
});

test("the notice has no gaps once servers ask", () => {
    const gaps = (["en", "zh"] as const).flatMap((lang) => read(fileOf("usage", lang)).split("\n").filter((line) => /^\s+text:.*(TO FILL IN|待填写)/.test(line)));
    assert.ok(!inUse() || gaps.length === 0, `USAGE_ADDRESS is set, and the notice still has ${gaps.length} gaps: src/i18n/usage.*.yaml`);
});
