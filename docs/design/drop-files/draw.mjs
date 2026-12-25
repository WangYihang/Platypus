// Draws the pictures of drop-files.md over the demo in the browser: after `pnpm run build:demo` in
// desktop/frontend, node docs/design/drop-files/draw.mjs [folder]
import fs from "node:fs";
import path from "node:path";
import { createRequire } from "node:module";
import { fileURLToPath } from "node:url";
const { chromium } = createRequire(import.meta.url)("playwright");
const here = fileURLToPath(new URL(".", import.meta.url));
const front = path.join(here, "../../../desktop/frontend/");
const SITE = "https://site.example.com/";
const TYPES = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".woff2": "font/woff2" };
const I = (name, cls = "size-4") => {
    const src = fs.readFileSync(`${front}node_modules/lucide-react/dist/esm/icons/${name}.mjs`, "utf8");
    const nodes = eval(`(${src.match(/__iconData = (\{[\s\S]*?\n\});/)[1]})`).node;
    return `<svg class="${cls}" style="flex:none;width:16px;height:16px" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">${nodes.map(([t, a]) => `<${t} ${Object.entries(a).filter(([k]) => k !== "key").map(([k, v]) => `${k}="${v}"`).join(" ")}/>`).join("")}</svg>`;
};

const css = `.dz *{box-sizing:border-box}.dz{font-size:13px;line-height:20px;color:var(--color-text-primary)}
.dz .over{position:absolute;inset:0;z-index:40;border:2px dashed var(--color-info);border-radius:8px;background:color-mix(in srgb,var(--color-background) 72%,transparent);display:grid;place-items:center;padding:12px}
.dz .no{border-color:var(--color-border-strong)}
.dz .card{background:var(--color-surface);border:1px solid var(--color-border);border-radius:8px;padding:12px 16px;box-shadow:0 8px 24px #0008;display:grid;gap:8px;max-width:100%}
.dz .panel{position:absolute;max-height:calc(100% - 16px);overflow:hidden;top:8px;right:8px;z-index:40;width:380px;max-width:calc(100% - 16px)}
.dz .row{display:flex;align-items:center;gap:8px;min-width:0}.dz .g{margin-left:auto}.dz .b{font-weight:500}.dz .s{color:var(--color-text-secondary)}.dz .x{font-size:12px;line-height:18px}
.dz .mono{font-family:var(--font-mono,monospace);word-break:break-all}.dz .btn{display:inline-flex;align-items:center;gap:6px;height:28px;padding:0 10px;border:1px solid var(--color-border);border-radius:6px;font-weight:500;white-space:nowrap;background:var(--color-background)}
.dz .pri{background:var(--color-brand);color:var(--color-brand-fg);border-color:var(--color-brand)}.dz .in{height:32px;line-height:30px;padding:0 10px;border:1px solid var(--color-border-strong);border-radius:6px;background:var(--color-background);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.dz .line{height:6px;border-radius:9px;background:var(--color-border);overflow:hidden}.dz .line i{display:block;height:100%;background:var(--color-info);border-radius:9px}
.dz .ok{color:var(--color-success)}.dz .info{color:var(--color-info)}.dz .warn{color:var(--color-warning)}
.dz .pick{border:1px solid var(--color-border);border-radius:6px;padding:8px 10px}.dz .on{border-color:var(--color-info)}
.dz.scr{container-type:inline-size;position:relative;width:100%;height:56vh;overflow:hidden;background:linear-gradient(135deg,#0b3a66,#1763a6 60%,#3b86c4);border-radius:8px}
.dz.scr.lin{background:linear-gradient(135deg,#2b1b3d,#5b2a52 60%,#a4453f)}
.dz .win{position:absolute;background:#f3f3f3;color:#1b1b1b;border:1px solid #8a8a8a;font-size:1.3cqw;line-height:2.2cqw;box-shadow:0 .5cqw 2cqw #0006}.dz .win b{display:block;background:#fff;padding:.3cqw 1cqw;font-weight:400}.dz .win p{margin:0;padding:.2cqw 1cqw;background:#fff}
.dz .tk{position:absolute;left:0;right:0;bottom:0;height:3.6cqw;background:#e9eef4;color:#1b1b1b;font-size:1.3cqw;line-height:3.6cqw;padding:0 1.2cqw;text-align:right}
.dz .bar{display:flex;flex-wrap:wrap;gap:8px;margin-bottom:8px}.dz .rec{color:var(--color-danger)}`;

const over = (icon, title, more, no) => `<div class="over ${no ? "no" : ""}"><div class="card" style="justify-items:center;text-align:center">${I(icon, no ? "s" : "info")}<div class="b">${title}</div><div class="s">${more}</div></div></div>`;
const file = (icon, cls, name, right, percent) => `<div class="row">${I(icon, cls)}<span class="mono x">${name}</span><span class="g s x" style="white-space:nowrap">${right}</span></div>${percent ? `<div class="line"><i style="width:${percent}%"></i></div>` : ""}`;
const panel = (html) => `<div class="card panel">${html}</div>`;
const btns = (...b) => `<div class="row" style="justify-content:flex-end">${b.map((t, i) => `<span class="btn ${i === b.length - 1 ? "pri" : ""}">${t}</span>`).join("")}</div>`;

const terminal = {
    "1-terminal-drag": over("upload", "松开即可上传到 <span class='mono'>/srv/share</span>", "这是终端当前所在的文件夹"),
    "2-terminal-done": panel(`<div class="b">正在上传到 <span class="mono">/srv/share</span></div>${file("circle-check", "ok", "零件图-0417.pdf", "2.1 MB")}${file("loader-circle", "info", "总装图.step", "612 MB / 1.4 GB", 44)}${file("clock", "s", "物料清单.xlsx", "等待中")}<div class="s x">文件归 root 所有，与这个终端的用户相同。</div><div class="row"><span class="btn g">取消</span></div>`),
    "3-terminal-ask": panel(`<div class="b">把 3 个文件上传到哪个文件夹？</div><div class="s">终端里正在运行 <span class="mono">ssh</span>，Platypus 无法确定当前文件夹。文件只能上传到 files-01，不会到 <span class="mono">ssh</span> 连接的主机上。</div><div class="in mono">/srv/share</div>${btns("取消", "上传")}`),
};
const screen = (cls, inner, title, rows, clock) => `<div class="dz"><div class="bar"><span class="btn rec">${I("circle-dot")}正在录像，包括你输入的所有内容</span><span class="btn">${I("unplug")}断开</span><span class="btn">${I("maximize")}全屏</span></div><div class="dz scr ${cls}"><div class="win" style="left:7%;top:10%;width:56%;height:60%"><b>${title}</b>${rows.map((r) => `<p>${r}</p>`).join("")}</div><div class="tk">${clock}</div>${inner}</div></div>`;
const windows = (inner) => screen("", inner, "下载", ["操作手册-二号线.pdf", "备件清单.xlsx"], "14:32　2026/12/25");
const linux = (inner) => screen("lin", inner, "主文件夹", ["桌面", "文档", "下载"], "12月25日 14:32");
const desktop = {
    "4-desktop-drag": windows(over("upload", "松开即可上传到 operator 的“下载”文件夹", "<span class='mono'>C:\\Users\\operator\\Downloads</span>")),
    "5-desktop-done": windows(panel(`<div class="row">${I("circle-check", "ok")}<span class="b">已上传到 operator 的“下载”文件夹</span></div><div class="mono x s">C:\\Users\\operator\\Downloads</div>${file("file", "s", "产线参数.csv", "48 KB")}${file("file", "s", "培训视频.mp4", "386 MB")}<div class="row"><span class="btn g">${I("copy")}复制路径</span><span class="btn">关闭</span></div>`)),
    "6-desktop-exists": windows(panel(`<div class="b">“产线参数.csv”已存在</div><div class="s">C:\\Users\\operator\\Downloads 中已有同名文件：46 KB，昨天 16:20 修改。要替换吗？</div><div class="row">${I("square", "s")}<span>对其余 2 个文件也这样处理</span></div><div class="row" style="justify-content:flex-end"><span class="btn">跳过</span><span class="btn" style="color:var(--color-danger)">替换</span></div>`)),
};
const vnc = {
    "7-desktop-ask": linux(panel(`<div class="b">这是谁的桌面？</div><div class="s">Platypus 无法确定是谁登录了这个桌面。文件会存到这个人的“下载”文件夹，并归其所有。</div><div class="pick on row">${I("circle-dot", "info")}<span class="b">zhaolx</span><span class="g s mono x">/home/zhaolx/下载</span></div><div class="pick row">${I("circle", "s")}<span class="b">operator</span><span class="g s mono x">/home/operator/下载</span></div><div class="pick row">${I("circle", "s")}<span>其他文件夹…</span></div>${btns("取消", "上传 1 个文件")}`)),
};

const b = await chromium.launch();
for (const [width, height] of [[1440, 900], [390, 844]]) {
    const page = await b.newPage({ viewport: { width, height }, deviceScaleFactor: 1.5 });
    await page.route("**/*", (r) => {
        const name = r.request().url().replace(/[?#].*/, "").slice(SITE.length) || "index.html";
        return r.fulfill({ contentType: TYPES[path.extname(name)] ?? "application/octet-stream", body: fs.readFileSync(`${front}dist-demo/${name}`) });
    });
    const open = async (at) => {
        await page.goto("about:blank");
        await page.goto(`${SITE}?lang=zh#/projects/${at}`);
        await page.addStyleTag({ content: css });
        await page.locator("h1").first().waitFor();
    };
    const shot = (name) => page.screenshot({ path: `${process.argv[2] ?? here}/${name}-${width}.png` });

    await open("plant/hosts/host-files-01/info");
    await page.getByRole("button", { name: "打开终端", exact: true }).first().click();
    await page.locator(".xterm-rows").getByText("root@files-01").first().waitFor();
    await page.locator(".xterm-helper-textarea").pressSequentially("cd /srv/share && ls\r");
    await page.waitForTimeout(800);
    // The dock higher, so that the panel fits.
    await page.getByRole("separator", { name: "终端高度" }).focus();
    for (let i = 0; i < 12; i++) await page.keyboard.press("ArrowUp");
    await page.locator(".xterm-helper-textarea").focus();
    for (const [name, html] of Object.entries(terminal)) {
        if (name.startsWith("3")) await page.locator(".xterm-helper-textarea").pressSequentially("ssh zhaolx@mes-01");
        await page.evaluate((h) => {
            document.querySelector(".dz")?.remove();
            const at = document.querySelector(".xterm").parentElement;
            at.style.position = "relative";
            at.insertAdjacentHTML("beforeend", `<div class="dz">${h}</div>`);
        }, html);
        await shot(name);
    }
    for (const [host, pages] of [["line-02", desktop], ["mes-01", vnc]]) {
        await open(`plant/hosts/host-${host}/desktop`);
        await page.getByText("远程桌面").last().waitFor();
        await page.waitForTimeout(500);
        for (const [name, html] of Object.entries(pages)) {
            await page.evaluate((h) => {
                const old = document.querySelector(".dz") ?? document.querySelector("#main [role=alert], #main [data-slot=alert]");
                old.insertAdjacentHTML("beforebegin", h);
                old.remove();
            }, html);
            await page.locator(".dz .bar").evaluate((e) => e.scrollIntoView());
            await shot(name);
        }
    }
    await page.close();
}
await b.close();
