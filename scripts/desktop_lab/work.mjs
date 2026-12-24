// Half a minute of ordinary work: typing, a long listing, a window moved
// about, reading. How much of a recording that would be.
import { DESKTOPS, open, sh, sleep } from "./measure.mjs";
const name = process.argv[2], d = DESKTOPS[name];
const { browser, page } = await open(name);
await sleep(name === "xrdp" ? 4000 : 2000);
sh("rdlab-host", `pkill xterm; su demo -c 'export DISPLAY=${d.display} XAUTHORITY=/home/demo/.Xauthority; setsid xterm -geometry 100x35+20+40 >/dev/null 2>&1 &'`);
await sleep(1500);
const up = async () => Number((await (await fetch("http://127.0.0.1:19444/bytes")).text()).split(" ")[0]);
const box = await page.getByTestId("desktop").boundingBox();
const [x, y] = [box.x + 200, box.y + 48];
await page.mouse.click(x, y);
const before = await up(), start = Date.now();
for (let i = 0; i < 3; i++) {
    await page.keyboard.type("ls -l /usr/lib/x86_64-linux-gnu", { delay: 90 });
    await page.keyboard.press("Enter");
    await sleep(2500);
}
await page.mouse.move(x, y);
await page.mouse.down();
for (let i = 0; i < 60; i++) { await page.mouse.move(x + 3 * i, y + 2 * i); await sleep(25); }
await page.mouse.up();
await sleep(Math.max(0, 30000 - (Date.now() - start)));
const MB = ((await up()) - before) / 1e6;
console.log(`${name}: ${MB.toFixed(2)} MB in 30 s, ${(MB * 120).toFixed(0)} MB an hour`);
await browser.close();
