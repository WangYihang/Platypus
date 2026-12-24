import assert from "node:assert/strict";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import { test } from "node:test";
import { rebuild } from "../worker.ts";

test("without the secret there is no request, only a line in the log", async (t) => {
    const log = t.mock.method(console, "log", () => {}), ask = t.mock.method(globalThis, "fetch");
    await rebuild(undefined);
    assert.equal(log.mock.callCount(), 1);
    assert.equal(ask.mock.callCount(), 0);
});

test("the hook gets one POST; when it fails, nothing names its address", async (t) => {
    const log = t.mock.method(console, "log", () => {});
    let status = 200;
    const asked: string[] = [];
    const server = createServer((q, a) => { asked.push(`${q.method} ${q.url}`); a.writeHead(status).end(); });
    await new Promise<void>((done) => { server.listen(0, "127.0.0.1", done); });
    const hook = `http://127.0.0.1:${(server.address() as AddressInfo).port}/secret`;
    await rebuild(hook);
    status = 500;
    await assert.rejects(rebuild(hook), { message: "The deploy hook answered 500" });
    server.closeAllConnections();
    await new Promise((done) => { server.close(done); });
    await assert.rejects(rebuild(hook), { message: "The deploy hook did not answer" });
    await assert.rejects(rebuild("secret, but no address"), { message: "The deploy hook did not answer" });
    assert.deepEqual(asked, ["POST /secret", "POST /secret"]);
    assert.equal(log.mock.callCount(), 0);
});
