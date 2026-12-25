// Draws the pictures of share-terminal.md: node docs/design/share-terminal/draw.mjs
import fs from "node:fs";
import { createRequire } from "node:module";
import { fileURLToPath } from "node:url";
const { chromium } = createRequire(import.meta.url)("playwright");
const here = fileURLToPath(new URL(".", import.meta.url));
const front = here + "../../../desktop/frontend/";
const tokens = fs.readFileSync(front + "src/style.css", "utf8").match(/@theme static \{([\s\S]*?)\n\}/)[1].replace(/--(color|text)-\*: initial;/g, "");
const font = (dir, name) => "data:font/woff2;base64," + fs.readFileSync(`${front}node_modules/geist/dist/fonts/${dir}/${name}`).toString("base64");
const I = (name, cls = "") => {
    const src = fs.readFileSync(`${front}node_modules/lucide-react/dist/esm/icons/${name}.mjs`, "utf8");
    const nodes = eval(`(${src.match(/__iconData = (\{[\s\S]*?\n\});/)[1]})`).node;
    return `<svg class="i ${cls}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">${nodes.map(([t, a]) => `<${t} ${Object.entries(a).filter(([k]) => k !== "key").map(([k, v]) => `${k}="${v}"`).join(" ")}/>`).join("")}</svg>`;
};
const css = `:root{${tokens}}
@font-face{font-family:Geist;src:url(${font("geist-sans", "Geist-Variable.woff2")});font-weight:100 900}
@font-face{font-family:"Geist Mono";src:url(${font("geist-mono", "GeistMono-Variable.woff2")});font-weight:100 900}
*{box-sizing:border-box;margin:0}body{background:var(--color-main);color:var(--color-text-primary);font:13px/20px Geist,"Noto Sans CJK SC",sans-serif;text-autospace:normal;height:100vh;display:flex;flex-direction:column;overflow:hidden}
.i{width:16px;height:16px;flex:none}.sm{width:14px;height:14px}.s{color:var(--color-text-secondary)}.b{font-weight:500}.g{margin-left:auto}
.row{display:flex;align-items:center;gap:8px;min-width:0}.mono,pre{font-family:"Geist Mono","Noto Sans Mono CJK SC",monospace}
header,nav{background:var(--color-rail);display:flex;align-items:center;padding:0 32px;gap:12px}header{height:56px;font-weight:500;font-size:14px}nav{height:44px;gap:28px;color:var(--color-text-secondary);border-bottom:1px solid var(--color-border);font-size:14px;white-space:nowrap;overflow:hidden}
nav .on{color:var(--color-text-primary);border-bottom:2px solid;height:44px;line-height:42px}.sl{color:var(--color-border-strong)}
.btn{display:inline-flex;align-items:center;gap:8px;height:32px;padding:0 12px;border:1px solid var(--color-border);border-radius:6px;background:var(--color-main);font-weight:500;white-space:nowrap;flex:none}.btn.x{height:28px;padding:0 10px}
.pri{background:var(--color-brand);color:var(--color-brand-fg);border-color:var(--color-brand)}.av{width:32px;height:32px;border:1px solid var(--color-border);border-radius:99px;display:grid;place-items:center;font-size:12px}
main{flex:1;min-height:0;padding:24px 32px;overflow:hidden;position:relative}h1{font-size:28px;line-height:36px;font-weight:600}h2{font-size:14px;font-weight:600}
.dock{background:var(--color-rail);border-top:1px solid var(--color-border);position:relative;display:flex;flex-direction:column}
.tabs{height:36px;padding:0 24px;display:flex;align-items:center;gap:8px;flex:none}.tab{height:36px;display:flex;align-items:center;gap:8px;padding:0 8px;border-bottom:2px solid}
.bar{display:flex;align-items:center;gap:8px;padding:6px 32px;border-top:1px solid var(--color-border);min-height:40px;flex:none;flex-wrap:wrap}.bar.q{background:var(--color-info-soft)}.bar.w{background:var(--color-warning-soft)}
.i.info{color:var(--color-info)}.i.warn{color:var(--color-warning)}.i.ok{color:var(--color-success)}
.term{flex:1;background:var(--color-main);border-top:1px solid var(--color-border);padding:12px 32px;overflow:hidden}pre{font-size:13px;line-height:20px}.gr{color:var(--color-success)}.bl{color:var(--color-ansi-blue)}.cur{background:#fafafa;color:#0d0d0d}
.pop{position:absolute;right:32px;width:380px;background:var(--color-surface);border:1px solid var(--color-border);border-radius:8px;padding:16px;display:grid;gap:12px;box-shadow:0 8px 24px #0008;z-index:2}.in{flex:1;min-width:0;height:32px;line-height:30px;padding:0 10px;border:1px solid var(--color-border);border-radius:6px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:12px;background:var(--color-main)}
.list{border:1px solid var(--color-border);border-radius:8px;margin-top:12px}.list>div{min-height:44px;padding:6px 16px;display:flex;align-items:center;gap:12px;border-top:1px solid var(--color-border)}.list>div:first-child{border:0}
.badge{border:1px solid var(--color-border);border-radius:4px;padding:0 6px;font-size:12px}foot{display:flex;height:32px;align-items:center;gap:8px;padding:0 32px;background:var(--color-rail);border-top:1px solid var(--color-border);font-size:12px;color:var(--color-text-secondary);flex:none}.dot{width:6px;height:6px;border-radius:9px;background:var(--color-success)}
.play{border:1px solid var(--color-border);border-radius:8px;background:#121314;position:relative;margin:16px 0 12px}.keys{position:absolute;left:0;right:0;bottom:52px;display:flex;justify-content:center;gap:8px}.key{background:var(--color-surface);border:1px solid var(--color-border-strong);border-radius:8px;padding:6px 12px;font-size:20px;line-height:28px;box-shadow:0 8px 24px #0008}.who{font-size:13px;display:flex;align-items:center;gap:6px}
.pb{display:flex;align-items:center;gap:12px;padding:10px 16px;border-top:1px solid var(--color-border)}.line{flex:1;height:8px;border-radius:4px;background:var(--color-surface-hover);position:relative}.line i{position:absolute;top:0;bottom:0;border-radius:4px}
.m{display:none}@media(max-width:600px){.d{display:none!important}.m{display:flex}header,main,foot{padding-left:16px;padding-right:16px}nav{padding:0 16px;gap:20px}main{padding-top:16px}.tabs{padding:0 8px}.bar,.term{padding-left:16px;padding-right:16px}.pop{left:16px;right:16px;width:auto}h1{font-size:20px;line-height:28px}.sh{overflow:hidden;white-space:nowrap}pre{overflow:hidden}.bar{flex-wrap:nowrap}.bar .t{flex:1}.bar .g{flex:none}.ag{margin-left:auto}}`;
const head = (who = "WL", on = "主机") => `<header>${I("diamond")}<span class="d">Platypus</span><span class="sl">/</span>Default<span class="sl">/</span>web-fra-01<span class="g row"><span class="btn d s" style="width:220px">${I("search")}搜索或执行操作…</span><span class="btn" style="padding:0 7px">${I("refresh-cw")}</span><span class="av">${who}</span></span></header>
<nav>${["概览", "主机", "告警", "活动", "安全", "主机资产", "设置"].map((n) => `<span class="${n === on ? "on" : ""}">${n}</span>`).join("")}</nav>`;
const host = `<main><div class="row" style="align-items:center;gap:12px"><h1>web-fra-01</h1><span class="dot"></span><span class="s">在线</span><span class="g btn pri d">${I("square-terminal")}打开终端</span></div><p class="s" style="margin-top:4px">Ubuntu 24.04　192.0.2.11</p>`;
const work = (typing, admin) => `<h2 style="margin-top:28px">正在操作此主机</h2><div class="list">
<div>${I("square-terminal", "s")}<span class="b">wanglei</span><span class="s">终端</span><span class="g s d">42 分钟前开始</span>${admin ? `<span class="btn x ag">${I("eye", "sm")}查看</span><span class="btn x" style="color:var(--color-danger)">结束</span>` : ""}</div>
${typing ? `<div>${I("square-terminal", "s")}<span class="b">lina</span><span class="s">在共享终端中输入</span><span class="g s d">2 分钟前开始</span></div>` : ""}
<div>${I("cable", "s")}<span class="b">zhaomin</span><span class="s">隧道</span><span class="g s d">40 分钟前开始</span></div></div>`;
const p = `<span class="gr">root@web-fra-01</span>:<span class="bl">~</span># `;
const screen = `${p}systemctl status nginx --no-pager
<span class="gr">●</span> nginx.service - A high performance web server
     Loaded: loaded (/usr/lib/systemd/system/nginx.service; enabled)
     Active: <span class="gr">active (running)</span> since Mon 2026-12-21 08:12:40 UTC
   Main PID: 1204 (nginx)
${p}nginx -t
nginx: configuration file /etc/nginx/nginx.conf test is successful
${p}`;
const term = (more = `<span class="cur"> </span>`) => `<div class="term"><pre>${screen}${more}</pre></div>`;
const tabs = (n) => `<div class="tabs"><span class="tab b">${I("square-terminal")}web-fra-01 <span class="mono s">bash</span>${I("x", "sm s")}</span>${I("plus", "s")}<span class="g s d" style="font-size:12px">这个会话会录像，包括你输入的所有内容</span><span class="btn x g" style="margin-left:${n ? "8px" : "auto"}">${I("users", "sm")}${n ? `共享中 · ${n}` : "共享"}</span>${I("maximize-2", "sm s")}${I("chevron-down", "s")}</div>`;
const foot = `<foot><span class="dot"></span>已连接 platypus.example.com</foot>`;
const pages = {
    "1-share": head() + host + work() + `</main><div class="dock" style="height:400px"><div class="pop" style="top:44px"><h2>共享这个终端</h2><p class="s">打开链接的人会看到当前屏幕和之后的全部输出，看不到更早的内容。对方需要登录，并有权查看这台主机和录像。</p><div class="row"><span class="in mono">https://platypus.example.com/projects/default/terminals/7f3c…</span><span class="btn">${I("copy", "sm")}复制</span></div><div class="row s">${I("eye", "sm")}<span>lina、zhaomin 正在查看</span></div><div class="row"><span class="btn g">停止共享</span></div></div>${tabs("2 人")}${term()}</div>${foot}`,
    "2-ask": head() + host + work() + `</main><div class="dock" style="height:440px">${tabs("2 人")}<div class="bar q">${I("keyboard", "info")}<span class="t"><b class="b">lina</b> 请求在这个终端中输入</span><span class="g row"><span class="btn x">拒绝</span><span class="btn x pri">允许输入</span></span></div><div class="bar w">${I("triangle-exclamation-point", "warn")}<span class="t"><b class="b">zhaomin</b> 正在重启服务 <span class="mono">nginx.service</span>（14:32）</span><span class="g">${I("x", "sm s")}</span></div>${term()}</div>${foot}`,
    "3-typing": head() + host + work(true) + `</main><div class="dock" style="height:400px">${tabs("2 人")}<div class="bar">${I("keyboard", "ok")}<span class="t"><b class="b">lina</b> 可以在这个终端中输入</span><span class="g btn x">收回输入权限</span></div>${term(`tail -n 50 /var/log/nginx/err<span class="cur"> </span>`)}</div>${foot}`,
    "4-guest": head("LN") + `<main style="padding:0;display:flex;flex-direction:column"><div class="bar" style="border:0;min-height:52px;background:var(--color-rail)">${I("eye", "s")}<span class="t"><b class="b">wanglei</b> 在 web-fra-01 上的终端 <span class="s">· 你正在查看</span></span><span class="g row"><span class="btn x">${I("keyboard", "sm")}请求输入</span><span class="btn x">离开</span></span></div>${term()}<div class="bar s" style="font-size:12px">终端大小由 wanglei 的窗口决定（120 × 30）。会话有录像；获准输入后，你输入的所有内容也会记录。</div></main>${foot}`,
    "5-host": head("AD") + host + work(true, true) + `<p class="s" style="margin-top:12px">查看未共享的终端时，终端中会显示你的用户名。</p></main>${foot}`,
    "6-playback": head("AD", "活动") + `<main><h1>web-fra-01 · bash</h1><p class="s">wanglei　2026-12-25 14:20　18 分钟</p><div class="play"><pre style="padding:16px;height:300px;overflow:hidden">${screen}tail -n 50 /var/log/nginx/err</pre><div class="keys"><span class="key who s">${I("keyboard", "sm")}lina</span><span class="key mono">/var/log/nginx/err</span></div><div class="pb">${I("pause")}<span class="line"><i style="left:0;width:46%;background:color-mix(in srgb,var(--color-primary) 50%,transparent)"></i><i style="left:38%;width:2px;background:var(--color-info)"></i><i style="left:61%;width:2px;background:var(--color-info)"></i></span><span class="mono s" style="font-size:12px">8:17 / 18:02</span></div></div><div class="row">☑ 显示按键</div></main>${foot}`,
};
const b = await chromium.launch();
for (const [w, h, scale] of [[1440, 900, 1.5], [390, 844, 1.5]]) {
    const page = await b.newPage({ viewport: { width: w, height: h }, deviceScaleFactor: scale });
    for (const [name, html] of Object.entries(pages)) {
        await page.setContent(`<!doctype html><html lang="zh-CN"><style>${css}</style><body>${html}`);
        await page.evaluate(() => document.fonts.ready);
        await page.screenshot({ path: `${process.argv[2] ?? here}/${name}-${w}.png` });
    }
}
await b.close();
