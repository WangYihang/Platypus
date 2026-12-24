// Opens a desktop of the lab in the web UI, as a user does, and measures it.
//   node scripts/desktop_lab/measure.mjs shot|measure|probe NAME [OUT.png]
// Delay: from the keydown event in the page to the first animation frame in
// which the canvas shows the new picture. Its source is meter.c.
import { createRequire } from "node:module";
import { readFileSync } from "node:fs";
import { execFileSync } from "node:child_process";
const { chromium } = createRequire("/opt/node22/lib/node_modules/")("playwright");

const lab = JSON.parse(readFileSync("build/lab/lab.json", "utf8"));
const DESKTOPS = {
    tigervnc: { protocol: "vnc", port: "5901", password: "demo-pas", display: ":1" },
    direct: { protocol: "vnc", port: "5901", password: "demo-pas", display: ":1", direct: true },
    x11vnc: { protocol: "vnc", port: "5902", password: "demo-pas", display: ":2" },
    xrdp: { protocol: "rdp", port: "3389", user: "demo", password: "demo-pass-1", display: ":10" },
    nla: { protocol: "rdp", port: "3390", user: "demo", password: "demo-pass-1", display: ":3", nla: true },
};
const sh = (box, cmd) => execFileSync("docker", ["exec", box, "sh", "-c", cmd], { encoding: "utf8" }).trim();
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
export { lab, DESKTOPS, sh, sleep };

export async function open(name, { width = 1400, height = 1000, scale = 1, username = "root" } = {}) {
    const d = DESKTOPS[name];
    const browser = await chromium.launch({ args: ["--ignore-certificate-errors", "--no-proxy-server"] });
    const context = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width, height }, deviceScaleFactor: scale, bypassCSP: !!d.direct, permissions: ["clipboard-read", "clipboard-write"] });
    const page = await context.newPage();
    page.setDefaultTimeout(10000);
    page.on("console", (m) => ["error", "warning"].includes(m.type()) && console.error("  [page]", m.text().slice(0, 300)));
    page.on("pageerror", (e) => console.error("  [page error]", String(e).slice(0, 300)));
    if (d.direct)
        await page.addInitScript(() => {
            const Real = WebSocket;
            window.WebSocket = new Proxy(Real, { construct: (_, [url, p]) => new Real(String(url).includes("/desktop/ws") ? "ws://127.0.0.1:19445" : url, p) });
        });
    await page.goto(lab.base + "/login");
    const address = page.getByLabel("Server URL", { exact: true });
    await page.getByLabel("Username", { exact: true }).fill(username);
    if (await address.count()) await address.fill(lab.base);
    await page.getByLabel("Password", { exact: true }).fill(lab.password);
    await page.getByRole("button", { name: "Log in", exact: true }).click();
    await page.waitForURL(/\/projects/, { timeout: 15000 });
    await page.goto(`${lab.base}/projects/${lab.project.slug}/hosts/${lab.host.id}/desktop${process.env.LAB_QUERY ?? ""}`);
    await page.getByLabel("Protocol").selectOption(d.protocol);
    await page.getByLabel("Port").fill(d.port);
    if (d.user) await page.getByLabel("User", { exact: true }).fill(d.user);
    await page.getByLabel("Password").fill(d.password);
    if (d.protocol === "rdp") await page.getByLabel("NLA").setChecked(!!d.nla);
    const start = Date.now();
    await page.getByRole("button", { name: "Connect" }).click();
    await page.getByRole("status").filter({ hasText: /^open$/ }).or(page.locator("p[role=alert]")).first().waitFor({ timeout: 30000 });
    const alert = await page.locator("p[role=alert]").allTextContents();
    if (alert.length) throw new Error(alert.join());
    console.error(`  connected after ${Date.now() - start} ms`);
    await page.evaluate(() => {
        const box = document.querySelector("[data-testid=desktop]");
        const find = (r) => r.querySelector("canvas") ?? [...r.querySelectorAll("*")].map((e) => e.shadowRoot && find(e.shadowRoot)).find(Boolean);
        window.screenCanvas = () => find(box);
        const small = new OffscreenCanvas(288, 16).getContext("2d", { willReadFrequently: true });
        window.counter = () => {
            small.drawImage(window.screenCanvas(), 0, 0, 288, 16, 0, 0, 288, 16);
            const px = small.getImageData(0, 8, 288, 1).data;
            const on = (i) => px[(i * 16 + 8) * 4 + 1] > 127;
            if (!on(0) || on(17)) return -1;
            let c = 0;
            for (let i = 1; i <= 16; i++) c = c * 2 + (on(i) ? 1 : 0);
            return c;
        };
    });
    return { browser, page, d };
}

const quantile = (v, q) => [...v].sort((a, b) => a - b)[Math.min(v.length - 1, Math.floor(v.length * q))];

async function measure(name) {
    const { browser, page, d } = await open(name);
    await sleep(name === "xrdp" ? 5000 : 1500);
    sh("rdlab-host", "pkill -x meter; true");
    execFileSync("docker", ["exec", "-d", "-u", "demo", "rdlab-host", "sh", "-c", `DISPLAY=${d.display} XAUTHORITY=/home/demo/.Xauthority meter`]);
    const box = await page.getByTestId("desktop").boundingBox();
    await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
    await page.waitForFunction(() => window.counter() >= 0, null, { timeout: 20000 });
    await sleep(1500);
    const size = await page.evaluate(() => [window.screenCanvas().width, window.screenCanvas().height]);
    await page.evaluate(() => {
        window.delays = [];
        window.addEventListener("keydown", () => {
            const t = performance.now(), c = window.counter();
            const look = () => (window.counter() !== c && window.counter() >= 0 ? window.delays.push(performance.now() - t) : performance.now() - t < 5000 && requestAnimationFrame(look));
            requestAnimationFrame(look);
        }, true);
    });
    const line = async () => (await (await fetch("http://127.0.0.1:19444/bytes")).text()).split(" ").map(Number);
    const cpu = () => {
        const ticks = (b, p) => sh(b, `for x in $(pgrep -f '${p}'); do cat /proc/$x/stat 2>/dev/null; done`).split("\n").filter(Boolean).map((l) => l.slice(l.lastIndexOf(")") + 2).split(" ")).reduce((n, f) => n + +f[11] + +f[12], 0);
        return { server: ticks("rdlab-server", "^/build/platypus-server"), agent: ticks("rdlab-host", "^/build/platypus-agent"), desktop: ticks("rdlab-host", "^Xtigervnc|^x11vnc|^xrdp|^/usr/sbin/xrdp|Xorg|^freerdp-shadow") };
    };
    const during = async (seconds, f) => {
        const [u0, d0] = await line(), c0 = cpu(), t0 = Date.now();
        await f();
        const left = seconds * 1000 - (Date.now() - t0);
        if (left > 0) await sleep(left);
        const s = (Date.now() - t0) / 1000, [u1, d1] = await line(), c1 = cpu();
        // The desktop's bytes go up, from agent to server.
        return { mbit: (((u1 - u0) * 8) / 1e6 / s).toFixed(2), down_kbit: (((d1 - d0) * 8) / 1e3 / s).toFixed(0), cpu: Object.fromEntries(Object.keys(c0).map((k) => [k, Math.round((c1[k] - c0[k]) / s)])) };
    };
    const typing = await during(8, async () => {
        for (let i = 0; i < 40; i++) {
            await page.keyboard.press("a");
            await sleep(150 + Math.random() * 50);
        }
    });
    await sleep(500);
    const delays = await page.evaluate(() => window.delays);
    const idle = await during(3, async () => {});
    await page.keyboard.press("s");
    await sleep(2000);
    let scroll;
    const load = await during(8, async () => {
        scroll = await page.evaluate(() => new Promise((done) => {
            const start = performance.now(), seen = [];
            const look = () => {
                const c = window.counter();
                if (c >= 0 && c !== seen.at(-1)?.[1]) seen.push([performance.now(), c]);
                performance.now() - start < 7900 ? requestAnimationFrame(look) : done(seen);
            };
            look();
        }));
    });
    // Delay while the picture scrolls: the 's' that stops it, until it stands.
    const stop = await page.evaluate(() => { window.last = 0; let c = window.counter(); const look = () => { const n = window.counter(); if (n !== c) { c = n; window.last = performance.now(); } requestAnimationFrame(look); }; look(); window.addEventListener("keydown", () => (window.pressed = performance.now()), { capture: true, once: true }); });
    await page.keyboard.press("s");
    await sleep(2500);
    const settle = await page.evaluate(() => window.last - window.pressed);
    const gaps = scroll.slice(1).map((s, i) => s[0] - scroll[i][0]);
    console.log(JSON.stringify({ name, size, keys: delays.length, delay_ms: { median: Math.round(quantile(delays, 0.5)), p90: Math.round(quantile(delays, 0.9)), max: Math.round(Math.max(...delays)) },
        typing_kbit: Math.round(typing.mbit * 1000), idle_kbit: Math.round(idle.mbit * 1000), scroll: { fps: +(scroll.length / 7.9).toFixed(1), longest_gap_ms: Math.round(Math.max(0, ...gaps)), mbit: load.mbit, stops_after_ms: Math.round(settle), cpu_percent: load.cpu } }));
    sh("rdlab-host", "pkill -x meter; true");
    await browser.close();
}

const [, me, what, name, out] = process.argv;
if (me.endsWith("measure.mjs")) {
    if (what === "measure") await measure(name);
    if (what === "shot") {
        const { browser, page } = await open(name, { width: 1400, height: 1000 });
        await sleep(5000);
        await page.screenshot({ path: out });
        await browser.close();
    }
}
