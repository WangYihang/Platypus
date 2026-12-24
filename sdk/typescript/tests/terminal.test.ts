// host.terminal, against a server that follows sdk/terminals.json, as every client has to.
import assert from "node:assert/strict";
import { once } from "node:events";
import { createServer, type IncomingMessage } from "node:http";
import type { AddressInfo, Socket } from "node:net";
import { test, type TestContext } from "node:test";

import { WebSocket, WebSocketServer } from "ws";

import { ApiError, Client, ConnectionFailed, type Host, TerminalError } from "../src/index.ts";
import { Fake, readCases } from "./fake.ts";

interface Step {
    size?: [number, number]; typed?: string; times?: number; cancel?: number;
    say?: string; say_base64?: string; close?: number; reason?: string; break?: boolean;
}
interface Case {
    name: string;
    args?: { shell?: string; container?: string };
    client: { write?: string; times?: number; resize?: [number, number]; read?: string }[];
    server?: Step[];
    refuse?: { status: number; body: object };
    query?: string;
    output?: string; shell?: string; exit_code?: number;
    error?: string; code?: number; reason?: string;
}

/** A host behind a server that accepts a terminal with accept, or refuses it. */
async function hostOf(t: TestContext, accept: (ws: WebSocket, req: IncomingMessage) => void, refuse?: Case["refuse"], timeout = 5): Promise<Host> {
    const server = createServer((req, res) => {
        res.end(JSON.stringify(req.url === "/api/v1/projects" ? { projects: [{ id: "p1" }] } : { hosts: [{ id: "h1", agent_id: "a1" }] }));
    });
    const sockets = new WebSocketServer({ noServer: true });
    server.on("upgrade", (req: IncomingMessage, socket: Socket, head) => {
        assert.equal(req.url?.split("?")[0], "/api/v1/projects/p1/agents/a1/terminal/ws");
        assert.equal(req.headers.authorization, "Bearer pat_x");
        assert.equal(req.headers["sec-websocket-protocol"], "tty");
        if (!refuse) return sockets.handleUpgrade(req, socket, head, (ws) => accept(ws, req));
        const body = JSON.stringify(refuse.body);
        socket.end(`HTTP/1.1 ${refuse.status} No\r\nContent-Length: ${body.length}\r\nConnection: close\r\n\r\n${body}`);
    });
    server.listen(0, "127.0.0.1");
    await once(server, "listening");
    t.after(() => { sockets.clients.forEach((ws) => ws.terminate()); server.closeAllConnections(); server.close(); });
    const client = new Client({ address: `http://127.0.0.1:${(server.address() as AddressInfo).port}`, token: "pat_x", timeout });
    return client.host("h1");
}

/** Does the steps of the server. What does not come leaves the client waiting. */
async function follow(ws: WebSocket, steps: Step[]) {
    const messages: string[] = [];
    let wake = () => {};
    ws.on("message", (data) => { messages.push(data.toString()); wake(); });
    const next = async () => {
        while (messages.length === 0) await new Promise<void>((resolve) => (wake = resolve));
        return messages.shift() as string;
    };
    for (const s of steps) {
        if (s.size) assert.deepEqual(JSON.parse((await next()).replace(/^1/, "")), { columns: s.size[0], rows: s.size[1] });
        if (s.cancel) assert.deepEqual(JSON.parse((await next()).replace(/^2/, "")), { type: "cancel", id: s.cancel });
        if (s.typed) {
            const want = s.typed.repeat(s.times ?? 1);
            let got = "";
            while (got.length < want.length) got += (await next()).replace(/^0/, "");
            assert(got === want, `typed ${JSON.stringify(got.slice(0, 100))}`);
        }
        if (s.say) ws.send(Buffer.from(s.say));
        if (s.say_base64) ws.send(Buffer.from(s.say_base64, "base64"));
        if (s.close) ws.close(s.close, s.reason);
        if (s.break) ws.terminate();
    }
}

for (const c of readCases<Case>("terminals.json")) {
    test(c.name, { timeout: 10_000 }, async (t) => {
        let followed = Promise.resolve(), query: string | undefined;
        const host = await hostOf(t, (ws, req) => {
            query = req.url?.split("?")[1];
            followed = follow(ws, c.server ?? []).catch((e) => { ws.close(4999, String(e).slice(0, 100)); throw e; });
        }, c.refuse);
        let output = "", error: unknown;
        try {
            const terminal = await host.terminal(80, 24, c.args);
            if (c.shell) assert.equal(terminal.shell, c.shell);
            for (const s of c.client) {
                if (s.write) await terminal.write(s.write.repeat(s.times ?? 1));
                if (s.resize) await terminal.resize(...s.resize);
                while (s.read && !output.includes(s.read)) output += await terminal.read();
            }
            for await (const text of terminal) output += text;
            assert.equal(terminal.exitCode, c.exit_code);
            assert.equal(await terminal.read(), undefined);
        } catch (e) {
            error = e;
        }
        await followed;
        assert.equal(query, c.query);
        assert.equal(output, c.output ?? "");
        if (c.error === undefined) assert.ifError(error);
        else if (c.error === "ended") assert(error instanceof TerminalError && error.code === c.code && error.reason === c.reason, String(error));
        else if (c.error === "connection") assert(error instanceof ConnectionFailed, String(error));
        else assert(error instanceof ApiError && (error.code ?? "") === c.error && error.status === c.refuse?.status, String(error));
    });
}

test("a server that is silent", async (t) => {
    const host = await hostOf(t, (ws) => ws.once("message", () => ws.send(Buffer.from("4sh"))), undefined, 0.3);
    await assert.rejects((await host.terminal(80, 24)).read(), /nothing came for 0.3 seconds/);
});

test("a program that does not read stops the server, and loses nothing", async (t) => {
    const total = 200, size = 256 << 10;
    let sent = 0;
    const host = await hostOf(t, (ws) => ws.once("message", async () => {
        ws.send(Buffer.from("4sh"));
        for (let i = 0; i < total; i++) await new Promise<void>((resolve) => ws.send(Buffer.alloc(size, "0"), () => { sent++; resolve(); }));
        ws.close(1000, "exit:0");
    }));
    const terminal = await host.terminal(80, 24);
    await new Promise((resolve) => setTimeout(resolve, 300));
    assert(sent < total, "all of it is in the memory of the program");
    let length = 0;
    for await (const text of terminal) length += text.length;
    assert.equal(length, total * (size - 1));
});

test("close ends it, and then nothing can be written", async (t) => {
    let closed: Promise<unknown> = Promise.resolve();
    const host = await hostOf(t, (ws) => { closed = once(ws, "close"); void follow(ws, [{ size: [80, 24] }, { say: "4sh" }]); });
    const terminal = await host.terminal(80, 24);
    terminal.close();
    await closed;
    await assert.rejects(terminal.write("a"), ConnectionFailed);
    await assert.rejects(terminal.read(), ConnectionFailed);
});

test("no terminal past a transport of your own", async () => {
    await assert.rejects(new Fake().client.openTerminal("a1", {}), /transport of its own/);
});
