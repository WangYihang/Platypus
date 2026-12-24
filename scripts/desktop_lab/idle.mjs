// What a desktop sends while nobody does anything, in kbit/s.
import { open, sleep } from "./measure.mjs";
const { browser } = await open(process.argv[2]);
const up = async () => Number((await (await fetch("http://127.0.0.1:19444/bytes")).text()).split(" ")[0]);
await sleep(4000);
const before = await up();
await sleep(5000);
console.log(process.argv[2], Math.round(((await up()) - before) * 8 / 5000), "kbit/s");
await browser.close();
