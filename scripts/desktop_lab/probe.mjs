// What works beside the picture: node probe.mjs NAME [OUT.png]
import { DESKTOPS, open, sh, sleep } from "./measure.mjs";
const [, , name, out] = process.argv;
const d = DESKTOPS[name];
const on = (cmd) => sh("rdlab-host", `su demo -c 'export DISPLAY=${d.display} XAUTHORITY=/home/demo/.Xauthority LANG=C.UTF-8; ${cmd}'`);
const say = (what, value) => console.log(`${name}: ${what}: ${value}`);
const { browser, page } = await open(name);
await sleep(name === "xrdp" ? 5000 : 2000);
const size = () => page.evaluate(() => { const c = window.screenCanvas(); return `${c.width}x${c.height}`; });
// A file that the keys end up in.
sh("rdlab-host", `su demo -c 'export DISPLAY=${d.display} XAUTHORITY=/home/demo/.Xauthority LANG=C.UTF-8; rm -f /tmp/typed-${name}; setsid xterm -u8 -fa "WenQuanYi Zen Hei Mono" -fs 16 -geometry 70x12+20+20 -e sh -c "cat > /tmp/typed-${name}" >/dev/null 2>&1 &'`);
await sleep(1500);
on(`xdotool search --class xterm windowactivate --sync windowfocus mousemove --window %1 100 100 2>/dev/null; true`);
const box = await page.getByTestId("desktop").boundingBox();
await page.mouse.click(box.x + 200, box.y + 150);
await sleep(300);
const typed = () => sh("rdlab-host", `cat /tmp/typed-${name} 2>/dev/null || true`);
// With the Shift key, as on a keyboard: Playwright's type() leaves it out.
const SHIFTED = { "{": "[", "}": "]", '"': "'", "@": "2", "#": "3", "~": "`", ":": ";" };
for (const c of 'Hello /usr {"a": @#~}') {
    const base = SHIFTED[c] ?? (/[A-Z]/.test(c) ? c.toLowerCase() : undefined);
    if (base) await page.keyboard.down("Shift");
    await page.keyboard.press(c === " " ? "Space" : c);
    if (base) await page.keyboard.up("Shift");
    await sleep(40);
}
await page.keyboard.press("Enter");
await sleep(500);
say("typed with keys", JSON.stringify(typed()));
// An input method gives the finished text without keys.
const cdp = await page.context().newCDPSession(page);
await cdp.send("Input.imeSetComposition", { text: "nihao", selectionStart: 5, selectionEnd: 5 }).catch((e) => say("ime", e.message));
await cdp.send("Input.insertText", { text: "你好" });
await page.keyboard.press("Enter");
await sleep(500);
say("input method on the picture itself", JSON.stringify(typed().split("\n").slice(1).join("|")));
await page.getByLabel("Type text").fill("中文输入 é ß");
await page.getByLabel("Type text").press("Enter");
await sleep(800);
await page.mouse.click(box.x + 200, box.y + 150);
await page.keyboard.press("Enter");
await sleep(800);
say("text box", JSON.stringify(typed().split("\n").slice(-1)[0]));
if (out) await page.screenshot({ path: out });
// Clipboard both ways.
await page.getByRole("button", { name: "Disconnect" }).focus();
on(`printf "远程 → local" | xclip -selection clipboard -i >/dev/null 2>&1`);
await sleep(1500);
await page.mouse.click(box.x + 200, box.y + 150);
await sleep(1000);
say("clipboard of the host, read here", JSON.stringify(await page.evaluate(() => navigator.clipboard.readText()).catch(String)));
await page.getByRole("button", { name: "Disconnect" }).focus();
await page.evaluate(() => navigator.clipboard.writeText("local 剪贴板 → remote"));
await sleep(500);
await page.getByTestId("desktop").locator("canvas").first().focus().catch(() => {});
await page.mouse.click(box.x + 200, box.y + 150);
await sleep(1500);
say("clipboard here, read on the host", JSON.stringify(on("timeout 3 xclip -selection clipboard -o || echo nothing")));
const before = await size();
await page.setViewportSize({ width: 1100, height: 800 });
await sleep(2500);
say("size of the desktop, window made smaller", `${before} -> ${await size()}`);
await browser.close();
