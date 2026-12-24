// What every operation has, without a server: errors, retries, pages.
import assert from "node:assert/strict";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import { test } from "node:test";

import { ApiError, Client, ConnectionFailed, isCode, pages, PlatypusError } from "../src/index.ts";
import { Fake, readCases, type Said } from "./fake.ts";

interface Case {
    name: string;
    call: "read" | "change";
    answers: Said[];
    calls: number;
    pauses?: number[];
    error?: { status?: number; code?: string | null; permission?: string; retry_after?: number; connection?: boolean; not_platypus?: boolean };
}

for (const c of readCases<Case>("cases.json")) {
    test(c.name, async () => {
        const fake = new Fake(c.answers);
        const { api } = fake.client;
        const call = c.call === "read" ? api.listHosts("p") : api.bulkExec("p", { agent_ids: ["a"], command: "id", async: true });
        const error = await call.then(() => undefined, (e: unknown) => e);
        assert.equal(fake.requests.length, c.calls);
        assert.deepEqual(fake.pauses, c.pauses ?? []);
        for (const r of fake.requests) assert.deepEqual(r, fake.requests[0]);
        if (!c.error) assert.equal(error, undefined);
        else if (c.error.connection) assert(error instanceof ConnectionFailed);
        else if (c.error.not_platypus) assert.equal((error as Error).constructor, PlatypusError);
        else {
            assert(error instanceof ApiError);
            const { status, code = null, permission, retryAfter } = error;
            assert.deepEqual({ status, code, permission, retry_after: retryAfter }, { permission: undefined, retry_after: undefined, ...c.error });
            if (code) assert(isCode(error, code));
        }
    });
}

test("the address", () => {
    for (const address of ["http://platypus.test", "http://10.0.0.1", "http://127.0.0.1.evil.test", "platypus.test", "https://a:b@platypus.test", "https://platypus.test?x=1", "ftp://localhost"]) {
        assert.throws(() => new Client({ address, token: "pat_x" }), /the address must/, address);
    }
    for (const address of ["https://platypus.test:9443/", "http://localhost:8080", "http://127.0.0.1", "http://[::1]:80"]) {
        new Client({ address, token: "pat_x" });
    }
});

test("pages", async () => {
    const fake = new Fake([{ status: 200, body: { hosts: [], next_cursor: "c+1" } }, { status: 200, body: { hosts: [] } }]);
    let n = 0;
    for await (const page of pages((cursor) => fake.client.api.listHosts("p", { limit: 1, cursor }))) n += page.hosts ? 1 : 0;
    assert.equal(n, 2);
    assert.deepEqual(fake.requests.map((r) => r.do), ["GET /api/v1/projects/p/hosts?limit=1", "GET /api/v1/projects/p/hosts?cursor=c%2B1&limit=1"]);
});

test("sends bytes as they are, and escapes the path", async () => {
    const fake = new Fake([{ status: 200, body: {} }]);
    await fake.client.api.fsUpload("p/../q", "a", "/f", Uint8Array.of(0, 255));
    assert.equal(fake.last?.path.split("?")[0], "/api/v1/projects/p%2F..%2Fq/agents/a/fs/upload");
    assert.deepEqual(fake.last?.body, Uint8Array.of(0, 255));
    assert.equal(fake.last?.headers["Content-Type"], "application/octet-stream");
});

test("an answer that breaks off", async () => {
    const fake = new Fake([{ status: 200, text: '{"hosts"', cut: true }]);
    await assert.rejects(fake.client.api.listHosts("p"), ConnectionFailed);
});

test("over a real connection", async (t) => {
    const asked: string[] = [];
    const server = createServer((req, res) => {
        asked.push(`${req.method} ${req.url} ${req.headers.authorization} ${req.headers["content-length"]}`);
        if (req.url?.endsWith("/redirect")) res.writeHead(302, { Location: "/elsewhere" }).end();
        else if (req.url?.endsWith("/slow")) setTimeout(() => res.end("{}"), 5_000).unref();
        else res.end('{"id":"t"}');
    });
    await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
    t.after(() => { server.closeAllConnections(); server.close(); });
    const { port } = server.address() as AddressInfo;
    const { api } = new Client({ address: `http://127.0.0.1:${port}/below/`, token: "pat_x", timeout: 0.3, retries: 0 });
    assert.equal((await api.bulkTaskCancel("p", "ä")).id, "t");
    assert.equal(asked[0], "POST /below/api/v1/projects/p/bulk_tasks/%C3%A4/cancel Bearer pat_x 0");
    await assert.rejects(api.bulkTaskGet("p", "redirect"), (e) => e instanceof ApiError && e.status === 302);
    await assert.rejects(api.bulkTaskGet("p", "slow"), /nothing came for 0.3 seconds/);
    assert.equal(asked.length, 3, "a redirect is not followed");
});
