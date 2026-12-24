#!/usr/bin/env node
// Takes docs/screenshots/website-hero.webp, the still of the first screen's
// globe and terminal that the README shows, from the published website:
//
//   node scripts/hero.ts
import path from "node:path";
import { chromium } from "playwright-core";
import sharp from "sharp";
import { SITE } from "../site.config.ts";
import { REPO } from "../src/lib/data.ts";
import { must } from "../src/lib/util.ts";

const EDGE = 32;
// With reduced motion the first host and its whole terminal stand still.
const browser = await chromium.launch(process.env.CHROME ? { executablePath: process.env.CHROME } : {});
const page = await browser.newPage({ viewport: { width: 1440, height: 1100 }, deviceScaleFactor: 2, reducedMotion: "reduce" });
await page.goto(SITE, { waitUntil: "networkidle" });
await page.locator(".stage[data-ready]").waitFor();
await page.addStyleTag({ content: ".stage figcaption { visibility: hidden; }" });
const globe = must(await page.locator(".stage .globe").boundingBox(), "the globe");
const term = must(await page.locator(".stage .term").boundingBox(), "the terminal");
const still = await page.screenshot({
    clip: { x: term.x - EDGE, y: globe.y, width: term.width + 2 * EDGE, height: term.y + term.height + EDGE - globe.y },
});
await browser.close();
const { size, width, height } = await sharp(still).webp({ quality: 88 }).toFile(path.join(REPO, "docs/screenshots/website-hero.webp"));
console.log(`docs/screenshots/website-hero.webp: ${width} x ${height}, ${Math.round(size / 1000)} kB`);
