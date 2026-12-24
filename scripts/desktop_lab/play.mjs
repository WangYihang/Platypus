// Lab of docs/design/remote-desktop.md: plays a recording of record/main.go
// with noVNC, from the start and from seek points, and compares the pictures.
//   node scripts/desktop_lab/play.mjs FILE.pdr [picture.png]
import { createRequire } from "node:module";
import { createServer } from "node:http";
import { readFileSync } from "node:fs";
const { chromium } = createRequire("/opt/node22/lib/node_modules/")("playwright");
const [, , file, picture] = process.argv;
const novnc = "desktop/frontend/node_modules/@novnc/novnc/";
const server = createServer((q, r) => {
    if (q.url === "/") return r.setHeader("content-type", "text/html").end("<body style='margin:0'><div id=at style='width:1280px;height:800px'></div>");
    if (q.url === "/file") return r.end(readFileSync(file));
    r.setHeader("content-type", "text/javascript").end(readFileSync(novnc + q.url.replace(/^\/novnc\//, "")));
}).listen(0);
const browser = await chromium.launch({ args: ["--no-proxy-server"] });
const page = await browser.newPage({ viewport: { width: 1280, height: 800 } });
page.on("console", (m) => ["error", "warning"].includes(m.type()) && !/readback/.test(m.text()) && console.error("  [page]", m.text().slice(0, 300)));
page.on("pageerror", (e) => console.error("  [page error]", String(e).slice(0, 300)));
await page.goto(`http://127.0.0.1:${server.address().port}/`);

const result = await page.evaluate(async () => {
    const { default: RFB } = await import("/novnc/core/rfb.js");
    const bytes = new Uint8Array(await (await fetch("/file")).arrayBuffer());

    // Reading: a line of JSON, then blocks. A block that is cut off is left out.
    const read = (b) => {
        const nl = b.indexOf(10), head = JSON.parse(new TextDecoder().decode(b.subarray(0, nl))), blocks = [];
        const v = new DataView(b.buffer, b.byteOffset);
        for (let at = nl + 1; at + 16 <= b.length; ) {
            const n = v.getUint32(at + 12, true);
            if (b[at] !== 66 || at + 16 + n > b.length) break;
            blocks.push({ seek: b[at + 1] === 1, from: v.getUint32(at + 4, true), to: v.getUint32(at + 8, true), data: b.subarray(at + 16, at + 16 + n) });
            at += 16 + n;
        }
        return { head, blocks };
    };
    const messages = async (block) => {
        const b = new Uint8Array(await new Response(new Blob([block.data]).stream().pipeThrough(new DecompressionStream("gzip"))).arrayBuffer());
        const v = new DataView(b.buffer), out = [];
        for (let at = 0; at < b.length; ) {
            const n = v.getUint32(at + 4, true);
            out.push([v.getUint32(at, true), b.slice(at + 8, at + 8 + n)]);
            at += 8 + n;
        }
        return out;
    };
    // The unchanged live client on a connection that is only an object.
    const start = async (head) => {
        document.getElementById("at").replaceChildren();
        const wire = { binaryType: "arraybuffer", protocol: "", readyState: "open", send() {}, close() {}, onopen: null, onmessage: null, onclose: null, onerror: null };
        const rfb = new RFB(document.getElementById("at"), wire);
        rfb.viewOnly = true;
        const feed = (u) => wire.onmessage({ data: u.buffer.slice(u.byteOffset, u.byteOffset + u.byteLength) });
        const connected = new Promise((r) => rfb.addEventListener("connect", r));
        feed(new TextEncoder().encode("RFB 003.008\n"));
        feed(new Uint8Array([1, 1]));
        feed(new Uint8Array([0, 0, 0, 0]));
        const init = new Uint8Array(24);
        const v = new DataView(init.buffer);
        v.setUint16(0, head.width); v.setUint16(2, head.height);
        init.set([32, 24, 0, 1, 0, 255, 0, 255, 0, 255, 0, 8, 16], 4);
        feed(init);
        await connected;
        // Opens the zlib stream of ZRLE: one black point, painted over at once.
        feed(new Uint8Array([0, 0, 0, 1, 0, 0, 0, 0, 0, 1, 0, 1, 0, 0, 0, 16, 0, 0, 0, 11, 0x78, 1, 0, 4, 0, 251, 255, 1, 0, 0, 0]));
        const settled = async () => {
            while (rfb._sock._rQi < rfb._sock._rQlen || rfb._display.pending()) await new Promise((r) => setTimeout(r, 1));
        };
        return { feed, settled, rfb };
    };
    const hash = async () => {
        const c = document.querySelector("#at canvas"), px = c.getContext("2d").getImageData(0, 0, c.width, c.height).data;
        return [...new Uint8Array(await crypto.subtle.digest("SHA-256", px))].slice(0, 6).map((x) => x.toString(16).padStart(2, "0")).join("");
    };
    // The picture at a time, from the start or from the last seek point.
    const show = async (rec, ms, useSeek) => {
        const t = performance.now();
        const first = useSeek ? rec.blocks.findLastIndex((b, i) => i === 0 || (b.seek && b.from <= ms)) : 0;
        const p = await start(rec.head);
        for (const b of rec.blocks.slice(first)) {
            if (b.from > ms) break;
            for (const [at, m] of await messages(b)) if (at <= ms) { p.feed(m); }
            await p.settled();
        }
        return { ms: Math.round(performance.now() - t), hash: await hash() };
    };
    const rec = read(bytes), end = rec.blocks.at(-1).to, out = { blocks: rec.blocks.length, end, seeks: [] };
    out.all = await show(rec, end, false);
    for (const part of [0.3, 0.55, 0.8, 0.99]) {
        const at = Math.round(end * part), a = await show(rec, at, false), b = await show(rec, at, true);
        out.seeks.push({ at, from_start_ms: a.ms, from_seek_point_ms: b.ms, same: a.hash === b.hash });
    }
    // Cut off in the middle of a block.
    const cut = read(bytes.slice(0, Math.floor(bytes.length * 0.6)));
    out.cut = { blocks: cut.blocks.length, end: cut.blocks.at(-1).to, same: (await show(cut, cut.blocks.at(-1).to, false)).hash === (await show({ head: rec.head, blocks: rec.blocks.slice(0, cut.blocks.length) }, end, false)).hash };
    // Eight times as fast, and no pause longer than half a second of the recording.
    const p = await start(rec.head), t0 = performance.now();
    let clock = 0, before = rec.blocks[0].from, late = 0;
    for (const b of rec.blocks)
        for (const [at, m] of await messages(b)) {
            clock += Math.min(at - before, 500) / 8;
            before = at;
            const wait = clock - (performance.now() - t0);
            if (wait > 1) await new Promise((r) => setTimeout(r, wait));
            late = Math.max(late, -wait);
            p.feed(m);
        }
    await p.settled();
    out.fast = { took_ms: Math.round(performance.now() - t0), planned_ms: Math.round(clock), latest_ms: Math.round(late), same: (await hash()) === out.all.hash };
    return out;
});
console.log(JSON.stringify(result, null, 1));
if (picture) await page.screenshot({ path: picture });
await browser.close();
server.close();
