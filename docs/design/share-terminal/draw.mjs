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
.dw{border:1px solid var(--color-border);border-radius:6px;background:var(--color-main);overflow:hidden}.scr{container-type:inline-size;position:relative;aspect-ratio:16/9;margin:0 auto;width:100%;overflow:hidden;background:linear-gradient(135deg,#0b3a66,#1763a6 60%,#3b86c4)}
.win{position:absolute;background:#f3f3f3;color:#1b1b1b;border:1px solid #8a8a8a;font-size:1.25cqw;line-height:2.1cqw;box-shadow:0 .5cqw 2cqw #0006}.win>b{display:block;background:#fff;padding:.3cqw 1cqw;font-weight:400}.win div{display:grid;grid-template-columns:3fr 1fr 1fr;padding:0 1cqw;background:#fff}.win .se{background:#cce4f7}
.tk{position:absolute;left:0;right:0;bottom:0;height:3.6cqw;background:#e9eef4;color:#1b1b1b;font-size:1.2cqw;line-height:3.6cqw;padding:0 1.2cqw;text-align:right}.ptr{position:absolute;display:flex;align-items:flex-start;gap:2px}.ptr svg{width:16px;height:22px}.ptr span{background:var(--color-surface);border:1px solid var(--color-border-strong);border-radius:4px;padding:0 6px;font-size:12px;margin-top:12px}
.m{display:none}@media(max-width:600px){.d{display:none!important}.m{display:flex}header,main,foot{padding-left:16px;padding-right:16px}nav{padding:0 16px;gap:20px}main{padding-top:16px}.tabs{padding:0 8px}.bar,.term{padding-left:16px;padding-right:16px}.pop{left:16px;right:16px;width:auto}h1{font-size:20px;line-height:28px}.sh{overflow:hidden;white-space:nowrap}pre{overflow:hidden}.bar{flex-wrap:nowrap}.bar .t{flex:1}.bar .g{flex:none}.ag{margin-left:auto}}`;
const head = (who = "WL", on = "主机", at = "web-fra-01") => `<header>${I("diamond")}<span class="d">Platypus</span><span class="sl">/</span>Default<span class="sl">/</span>${at}<span class="g row"><span class="btn d s" style="width:220px">${I("search")}搜索或执行操作…</span><span class="btn" style="padding:0 7px">${I("refresh-cw")}</span><span class="av">${who}</span></span></header>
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
const ptr = (x, y, name) => `<span class="ptr" style="left:${x}%;top:${y}%"><svg viewBox="0 0 14 20"><path d="M1 1v16l4.2-4 2.6 6.2 2.6-1.1-2.6-6H13.6z" fill="#fafafa" stroke="#0d0d0d" stroke-width="1.2"/></svg>${name ? `<span>${name}</span>` : ""}</span>`;
const windows = (pointer) => `<div class="scr"><div class="win" style="left:9%;top:9%;width:58%;height:66%"><b>服务</b><div style="background:#f3f3f3"><span>名称</span><span>状态</span><span>启动类型</span></div>${[["Print Spooler", "正在运行", "自动"], ["Remote Desktop Services", "正在运行", "手动"], ["SQL Server (MSSQLSERVER)", "已停止", "自动", 1], ["Task Scheduler", "正在运行", "自动"], ["Windows Event Log", "正在运行", "自动"], ["Windows Time", "正在运行", "手动"], ["Windows Update", "", "手动"]].map(([a, c, d, on]) => `<div class="${on ? "se" : ""}"><span>${a}</span><span>${c}</span><span>${d}</span></div>`).join("")}</div>
<div class="win" style="left:52%;top:38%;width:40%;height:44%;background:#fff"><b>errorlog.txt - 记事本</b><pre style="font-size:1.15cqw;line-height:1.9cqw;padding:.6cqw 1cqw">2026-12-25 14:21:07 Server
  Error: 17053, Severity: 16
2026-12-25 14:21:07 Server
  There is not enough space
  on the disk. (D:)</pre></div><div class="tk">14:32　2026/12/25</div>${pointer}</div>`;
const dhost = `<main style="padding-top:16px"><div class="row" style="gap:12px"><h1>win-sql-01</h1><span class="dot"></span><span class="s">在线</span></div>`;
const dbar = (n) => `<div class="row" style="flex-wrap:wrap;margin:12px 0 8px"><span class="badge row" style="color:var(--color-danger);height:24px">${I("circle-dot", "sm")}正在录像，包括你输入的所有内容</span><span class="btn x">${I("unplug", "sm")}断开</span><span class="btn x">${I("maximize", "sm")}全屏</span><span class="btn x">Ctrl+Alt+Del</span><span class="in d s">使用输入法时在这里输入，按回车发送</span><span class="btn x">${I("users", "sm")}共享中 · ${n}</span></div>`;
const desk = (bar, pointer) => `<div class="dw">${bar}<div style="max-width:1060px;margin:0 auto">${windows(pointer)}</div></div>`;
const dask = `<div class="bar q" style="border:0">${I("mouse-pointer-click", "info")}<span class="t"><b class="b">lina</b> 请求操作这个桌面<span class="s">。对方将使用你登录的账户 Administrator</span></span><span class="g row"><span class="btn x">拒绝</span><span class="btn x pri">允许操作</span></span></div>`;
const pages = {
    "1-share": head() + host + work() + `</main><div class="dock" style="height:400px"><div class="pop" style="top:44px"><h2>共享这个终端</h2><p class="s">打开链接的人会看到当前屏幕和之后的全部输出，看不到更早的内容。对方需要登录，并有权查看这台主机和录像。</p><div class="row"><span class="in mono">https://platypus.example.com/projects/default/shared/7f3c…</span><span class="btn">${I("copy", "sm")}复制</span></div><div class="row s">${I("eye", "sm")}<span>lina、zhaomin 正在查看</span></div><div class="row"><span class="btn g">停止共享</span></div></div>${tabs("2 人")}${term()}</div>${foot}`,
    "2-ask": head() + host + work() + `</main><div class="dock" style="height:440px">${tabs("2 人")}<div class="bar q">${I("keyboard", "info")}<span class="t"><b class="b">lina</b> 请求在这个终端中输入</span><span class="g row"><span class="btn x">拒绝</span><span class="btn x pri">允许输入</span></span></div><div class="bar w">${I("triangle-exclamation-point", "warn")}<span class="t"><b class="b">zhaomin</b> 正在重启服务 <span class="mono">nginx.service</span>（14:32）</span><span class="g">${I("x", "sm s")}</span></div>${term()}</div>${foot}`,
    "3-typing": head() + host + work(true) + `</main><div class="dock" style="height:400px">${tabs("2 人")}<div class="bar">${I("keyboard", "ok")}<span class="t"><b class="b">lina</b> 可以在这个终端中输入</span><span class="g btn x">收回输入权限</span></div>${term(`tail -n 50 /var/log/nginx/err<span class="cur"> </span>`)}</div>${foot}`,
    "4-guest": head("LN") + `<main style="padding:0;display:flex;flex-direction:column"><div class="bar" style="border:0;min-height:52px;background:var(--color-rail)">${I("eye", "s")}<span class="t"><b class="b">wanglei</b> 在 web-fra-01 上的终端 <span class="s">· 你正在查看</span></span><span class="g row"><span class="btn x">${I("keyboard", "sm")}请求输入</span><span class="btn x">离开</span></span></div>${term()}<div class="bar s" style="font-size:12px">终端大小由 wanglei 的窗口决定（120 × 30）。会话有录像；获准输入后，你输入的所有内容也会记录。</div></main>${foot}`,
    "5-host": head("AD") + host + work(true, true) + `<p class="s" style="margin-top:12px">查看未共享的终端时，终端中会显示你的用户名。</p></main>${foot}`,
    "6-playback": head("AD", "活动") + `<main><h1>web-fra-01 · bash</h1><p class="s">wanglei　2026-12-25 14:20　18 分钟</p><div class="play"><pre style="padding:16px;height:300px;overflow:hidden">${screen}tail -n 50 /var/log/nginx/err</pre><div class="keys"><span class="key who s">${I("keyboard", "sm")}lina</span><span class="key mono">/var/log/nginx/err</span></div><div class="pb">${I("pause")}<span class="line"><i style="left:0;width:46%;background:color-mix(in srgb,var(--color-primary) 50%,transparent)"></i><i style="left:38%;width:2px;background:var(--color-info)"></i><i style="left:61%;width:2px;background:var(--color-info)"></i></span><span class="mono s" style="font-size:12px">8:17 / 18:02</span></div></div><div class="row">☑ 显示按键</div></main>${foot}`,
    "7-desktop-share": head("WL", "主机", "win-sql-01") + dhost + `<div style="position:relative">${dbar("1 人")}<div class="pop" style="top:36px;right:0;left:auto;max-width:100%"><h2>共享这个桌面</h2><div class="row" style="align-items:flex-start">${I("triangle-exclamation-point", "warn")}<span>共享的是整个屏幕：之后打开的窗口、弹出的通知和其他程序的内容，对方都能看到。</span></div><p class="s">对方需要登录，并有权查看这台主机和录像。对方看不到你输入的按键，也收不到剪贴板的内容。</p><div class="row"><span class="in mono">https://platypus.example.com/projects/default/shared/b20e…</span><span class="btn">${I("copy", "sm")}复制</span></div><div class="row s">${I("eye", "sm")}<span>lina 正在查看</span></div><div class="row"><span class="btn g">停止共享</span></div></div></div>` + desk("", ptr(30, 40)) + `</main>${foot}`,
    "8-desktop-ask": head("WL", "主机", "win-sql-01") + dhost + dbar("1 人") + desk(dask, ptr(30, 40)) + `</main>${foot}`,
    "9-desktop-control": head("WL", "主机", "win-sql-01") + dhost + dbar("1 人") + desk(`<div class="bar" style="border:0">${I("mouse-pointer-click", "ok")}<span class="t"><b class="b">lina</b> 可以操作这个桌面<span class="s d">。你按键或点击时，由你优先</span></span><span class="g btn x">收回操作权限</span></div>`, ptr(33, 31, "lina")) + `</main>${foot}`,
    "10-desktop-guest": head("LN", "主机", "win-sql-01") + `<main style="padding:0;display:flex;flex-direction:column"><div class="bar" style="border:0;min-height:52px;background:var(--color-rail)">${I("eye", "s")}<span class="t"><b class="b">wanglei</b> 在 win-sql-01 上的桌面 <span class="s">· 你正在查看</span></span><span class="g row"><span class="btn x">${I("mouse-pointer-click", "sm")}请求操作</span><span class="btn x">离开</span></span></div><div style="flex:1;display:grid;align-items:center;background:var(--color-main)"><div style="width:100%;max-width:1180px;margin:0 auto">${windows(ptr(30, 40, "wanglei"))}</div></div><div class="bar s" style="font-size:12px">会话有录像；获准操作后，你的按键和点击也会记录，密码也不例外。</div></main>${foot}`,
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
