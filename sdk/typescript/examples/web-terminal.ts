// A terminal in the browser: node web-terminal.ts web-1, then open the address it prints.
// Needs: npm install platypus-client ws @xterm/xterm
//
// The page talks to this program, and only this program knows the Platypus token.
// Your own site needs a check of its own who may open a terminal. Here that is a
// ticket, which stands behind the # of the address: no server and no log sees it.
import { randomBytes } from "node:crypto";
import { readFileSync } from "node:fs";
import { createServer, type IncomingMessage } from "node:http";
import { Client } from "platypus-client";
import { WebSocketServer } from "ws";

const page = `<!doctype html><link rel="stylesheet" href="/xterm.css"><body><script type="module">
import { Terminal } from "/xterm.mjs";
const screen = new Terminal({ cols: 100, rows: 30 });
screen.open(document.body);
const ws = new WebSocket("ws://" + location.host, location.hash.slice(1));
const open = new Promise((resolve) => (ws.onopen = resolve));
screen.onData(async (typed) => { await open; ws.send(typed); }); // nothing typed early gets lost
ws.onmessage = (message) => screen.write(message.data);
ws.onclose = (end) => screen.write("\\r\\n[" + (end.reason || "the connection broke") + "]");
</script>`;
const file = (name: string) => readFileSync(new URL(import.meta.resolve(`@xterm/xterm/${name}`)));
const files = new Map<string | undefined, [type: string, body: string | Buffer]>([
    ["/", ["text/html", page]], ["/xterm.mjs", ["text/javascript", file("lib/xterm.mjs")]], ["/xterm.css", ["text/css", file("css/xterm.css")]],
]);
const server = createServer((request, response) => {
    const [type, body] = files.get(request.url) ?? ["text/plain", "not here"];
    response.setHeader("Content-Type", type).end(body);
});

const host = await new Client().host(process.argv[2] ?? "");
const ticket = randomBytes(16).toString("hex");
const verifyClient = ({ req }: { req: IncomingMessage }) => req.headers["sec-websocket-protocol"] === ticket;
new WebSocketServer({ server, verifyClient }).on("connection", async (ws) => {
    const terminal = host.terminal(100, 30);
    ws.on("message", async (typed) => (await terminal).write(typed.toString()).catch(() => ws.close())); // waits for the shell
    ws.on("close", () => terminal.then((t) => t.close(), () => {}));
    try {
        for await (const text of await terminal) ws.send(text);
        ws.close(1000, `the shell ended with ${(await terminal).exitCode}`);
    } catch (e) {
        ws.close(1011, String(e).slice(0, 100));
    }
});
server.listen(0, "127.0.0.1", () => console.log(`http://127.0.0.1:${(server.address() as { port: number }).port}/#${ticket}`));
