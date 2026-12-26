// Draws the pictures of server-status.md over the demo in the browser: after `pnpm run build:demo` in
// desktop/frontend, node docs/design/server-status/draw.mjs [folder]
import fs from "node:fs";
import path from "node:path";
import { createRequire } from "node:module";
import { fileURLToPath } from "node:url";
const { chromium } = createRequire(import.meta.url)("playwright");
const here = fileURLToPath(new URL(".", import.meta.url));
const front = path.join(here, "../../../desktop/frontend/");
const SITE = "https://site.example.com/";
const TYPES = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".woff2": "font/woff2" };
const NAMES = ["circle-check", "circle-exclamation-point", "circle-question-mark", "refresh-cw", "triangle-exclamation-point"];
const ICONS = Object.fromEntries(await Promise.all(NAMES.map(async (n) => [n, (await import(`${front}node_modules/lucide-react/dist/esm/icons/${n}.mjs`)).__iconData.node])));
const icon = (name, cls) => {
    return `<svg class="${cls}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">${ICONS[name].map(([t, a]) => `<${t} ${Object.entries(a).filter(([k]) => k !== "key").map(([k, v]) => `${k}="${v}"`).join(" ")}/>`).join("")}</svg>`;
};

const css = `.ss{border:1px solid var(--color-border);border-radius:8px;font-size:14px;line-height:20px;color:var(--color-text-primary)}
.ss svg,.bar svg{width:14px;height:14px;flex:none}.ss .ok{color:var(--color-success)}.ss .warn{color:var(--color-warning)}.ss .bad{color:var(--color-danger)}.ss .unknown{color:var(--color-text-secondary)}
.ss header{display:flex;align-items:center;gap:10px;min-height:48px;padding:12px 16px;font-size:16px;font-weight:600}.ss header svg{width:18px;height:18px}
.ss .r{display:grid;grid-template-columns:72px 176px minmax(0,1fr) auto;column-gap:16px;padding:9px 16px;border-top:1px solid var(--color-border);align-items:start}
.ss .st{display:flex;align-items:center;gap:6px;white-space:nowrap}.ss .r:not(.p) .st span,.ss .r:not(.p) .why{color:var(--color-text-secondary)}
.ss .p{padding-block:12px}.ss .p .n{font-weight:500}.ss .do{margin-top:4px;color:var(--color-text-secondary)}.ss .t{color:var(--color-text-secondary);white-space:nowrap;font-variant-numeric:tabular-nums}
.ss u,.bar u{text-underline-offset:2px;color:var(--color-text-primary)}.ss .n,.ss .why,.ss .do{overflow-wrap:anywhere}
.cap{font-size:14px;color:var(--color-text-secondary);margin-bottom:-4px}.bar{display:flex;align-items:center;gap:8px}.bar i{width:6px;height:6px;border-radius:50%;background:var(--color-danger)}
@media(max-width:767px){.ss .r{grid-template-columns:minmax(0,1fr) auto;row-gap:2px}.ss .n{grid-area:1/1}.ss .st{grid-area:1/2;justify-self:end}.ss .why{grid-area:2/1/3/3}.ss .r:not(.p) .why{grid-area:2/1}.ss .t{grid-area:2/2;text-align:right}.ss .p .t{grid-area:3/1/4/3;text-align:left}.bar .wide{display:none}}`;

const SIGN = { ok: "circle-check", warn: "triangle-exclamation-point", bad: "circle-exclamation-point", unknown: "circle-question-mark" };
const WORDS = {
    zh: { ok: "正常", warn: "警告", bad: "异常", unknown: "未知", now: "刚刚", subtitle: "服务端的检查结果、资源用量和版本", caption: "正在响应你的服务端进程，每秒更新。" },
    en: { ok: "OK", warn: "Warning", bad: "Problem", unknown: "Not known", now: "just now", subtitle: "Checks of the server, what it uses, and its version", caption: "The server process that answers you, updated every second." },
};
const problems = [
    ["bad", "磁盘 /data", "剩余 148 MiB，共 80.0 GiB。录像占用最多：71.3 GiB。", "自今天 09:52", "磁盘写满后，服务端不能保存任何数据。请删除旧录像或缩短<u>录像的保留时间</u>，或者扩大磁盘：<u>如何安全地腾出空间</u>。"],
    ["bad", "告警渠道“运维值班群”", "飞书拒绝了签名。3 条消息没有送达。", "自 12月25日 21:14", "请检查<u>这个渠道</u>的签名密钥，然后发送测试消息。没有送达的消息可以在发送记录里重新发送。"],
];
const PAGES = {
    "1-well": ["zh", "ok", "服务端运行正常", [
        ["ok", "数据库", "SQLite，读写正常"],
        ["ok", "文件存储", "本地目录 /data，可以写入"],
        ["ok", "磁盘 /data", "剩余 60.0 GiB，共 80.0 GiB"],
        ["ok", "备份", "最近一次备份：SIZE", "BACKUP"],
        ["ok", "告警发送", "3 个渠道，最近的消息均已送达", "12 分钟前"],
        ["ok", "TLS 证书", "platypus.example.com，2027年3月14日到期"],
        ["ok", "安全更新", "当前版本没有已知的安全问题", "4 小时前"],
    ]],
    "2-problems": ["zh", "bad", "2 个问题需要处理", [
        ...problems,
        ["ok", "数据库", "SQLite，读写正常"],
        ["ok", "文件存储", "本地目录 /data，可以写入"],
        ["ok", "备份", "最近一次备份：SIZE", "BACKUP"],
        ["ok", "告警发送", "其他 2 个渠道，最近的消息均已送达", "12 分钟前"],
        ["ok", "TLS 证书", "platypus.example.com，2027年3月14日到期"],
        ["ok", "安全更新", "当前版本没有已知的安全问题", "4 小时前"],
    ]],
    "3-not-known": ["zh", "unknown", "没有发现问题，1 项状态未知", [
        ["unknown", "备份", "数据库在 PostgreSQL 里，服务端无法得知它是否有备份。", "刚刚", "请确认数据库定期备份：<u>如何备份 PostgreSQL</u>。确认后，可以在<u>设置</u>里关闭这项检查。"],
        ["ok", "数据库", "PostgreSQL，读写正常"],
        ["ok", "文件存储", "S3 存储桶 platypus-files，可以访问"],
        ["ok", "副本", "3 个副本在线，后台任务由 platypus-0 运行"],
        ["ok", "磁盘", "3 个副本的空间都充足。最少的是 platypus-2：剩余 12.6 GiB，共 20.0 GiB"],
        ["ok", "告警发送", "3 个渠道，最近的消息均已送达", "12 分钟前"],
        ["ok", "安全更新", "当前版本没有已知的安全问题", "4 小时前"],
    ]],
    "4-problems-en": ["en", "bad", "2 problems need attention", [
        ["bad", "Disk /data", "148 MiB free of 80.0 GiB. Recordings take the most: 71.3 GiB.", "since today 09:52", "A full disk stops the server from saving anything. Delete old recordings, shorten <u>how long they are kept</u>, or enlarge the disk: <u>how to do it</u>."],
        ["bad", "Alert channel “On-call”", "Feishu refused the signature. 3 messages did not arrive.", "since Dec 25 21:14", "Check the signing key of <u>this channel</u>, then send a test message. Messages that did not arrive can be sent again from its list of messages."],
        ["ok", "Database", "SQLite, can be read and written"],
        ["ok", "File storage", "Local folder /data, can be written"],
        ["ok", "Backup", "Last backup: SIZE", "BACKUP"],
        ["ok", "Sending of alerts", "2 other channels, their latest messages arrived", "12m ago"],
        ["ok", "TLS certificate", "platypus.example.com, valid until Mar 14, 2027"],
        ["ok", "Security updates", "This version has no known security problem", "4h ago"],
    ]],
};
const sign = (state) => icon(SIGN[state], state);
const card = (w, state, title, rows) => `<div class="ss"><header>${sign(state)}<span>${title}</span></header>${rows.map(([s, name, why, at, fix]) => `<div class="r ${s === "ok" ? "" : "p"}"><div class="st">${sign(s)}<span>${w[s]}</span></div><div class="n">${name}</div><div class="why">${why}${fix ? `<div class="do">${fix}</div>` : ""}</div><div class="t">${at ?? w.now}</div></div>`).join("")}</div>`;
// The right end of the status bar: the problems, a newer web UI, the version.
const bar = (name) => ({
    "2-problems": `<span class="bar"><i></i><span><span class="wide">服务端有 </span>2 个问题</span></span>`,
    "3-not-known": `<span class="bar">${icon("refresh-cw", "")}<span class="wide">服务端已更新到 v2.8.1</span><u>重新加载</u></span>`,
    "4-problems-en": `<span class="bar"><i></i>2 server problems</span>`,
})[name] ?? "";

const b = await chromium.launch();
const draw = async ([width, height], [name, [lang, state, title, rows]]) => {
    const page = await b.newPage({ viewport: { width, height }, deviceScaleFactor: 1.5, timezoneId: "Asia/Shanghai", locale: lang === "zh" ? "zh-CN" : "en-US" });
    await page.clock.install({ time: new Date("2026-12-26T10:24:00+08:00") });
    await page.route("**/*", (r) => {
        const file = r.request().url().replace(/[?#].*/, "").slice(SITE.length) || "index.html";
        return r.fulfill({ contentType: TYPES[path.extname(file)] ?? "application/octet-stream", body: fs.readFileSync(`${front}dist-demo/${file}`) });
    });
    await page.goto(`${SITE}?lang=${lang}#/admin/server`);
    await page.addStyleTag({ content: css });
    await page.locator("[data-slot=card] dl").nth(2).waitFor();
    for (let i = 0; i < 40; i++) { // for the lines of the last minute
        await page.clock.runFor(1_000);
        await page.waitForTimeout(40);
    }
    await page.evaluate(({ html, w, right, name }) => {
        const tiles = document.querySelector("[data-testid=metric-card]").parentElement;
        const cards = [...tiles.parentElement.querySelectorAll(":scope > [data-slot=card]")];
        const [storage, backup] = cards.map((c) => [...c.querySelectorAll("dl > div")]);
        const value = (row, text) => (row.querySelector("dd").textContent = text);
        const [when, size] = backup.map((row) => row.querySelector("dd").textContent);
        tiles.insertAdjacentHTML("beforebegin", html.replace("BACKUP", when).replace("SIZE", size) + `<div class="cap">${w.caption}</div>`);
        document.querySelector("header h1").parentElement.nextElementSibling.textContent = w.subtitle;
        if (name.includes("problems")) {
            value(storage[0], w.now === "刚刚" ? "剩余 148 MiB，共 80.0 GiB" : "148 MiB free of 80.0 GiB");
            value(storage[1], "71.3 GiB");
        }
        if (name.includes("not-known")) {
            value(storage[0], "剩余 14.1 GiB，共 20.0 GiB");
            value(storage[1], "18.2 MiB");
            storage[2].remove();
            storage[3].remove();
        }
        const end = document.querySelector("[data-testid=transfers-button]").parentElement;
        end.insertAdjacentHTML("afterbegin", right);
        if (innerWidth > 767) end.insertAdjacentHTML("beforeend", `<span>${name.includes("not-known") ? "v2.8.1" : "v2.8.0"}</span>`);
        // The bar of the demo is not part of the product.
        document.querySelector("[data-testid=demo-bar]")?.remove();
    }, { html: card(WORDS[lang], state, title, rows), w: WORDS[lang], right: bar(name), name });
    if (width < 768) { // as high as the checks, and a bit of what follows
        const over = await page.locator(".cap").evaluate((e) => e.getBoundingClientRect().bottom);
        await page.setViewportSize({ width, height: Math.max(height, Math.ceil(over) + 170) });
    }
    await page.screenshot({ path: `${process.argv[2] ?? here}/${name}-${width}.png` });
    await page.close();
};
const all = Object.entries(PAGES);
await Promise.all([...all.map((p) => draw([1440, 1000], p)), ...all.filter(([, [lang]]) => lang === "zh").map((p) => draw([390, 844], p))]);
await b.close();
