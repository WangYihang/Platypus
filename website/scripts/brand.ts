#!/usr/bin/env node
// Makes the copies and pictures of the logo that cannot be used from docs/brand/:
//
//   node scripts/brand.ts
import { copyFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { load } from "js-yaml";
import sharp from "sharp";
import { REPO, WEB, read } from "../src/lib/data.ts";

const at = (file: string) => path.join(REPO, file);
const drawing = (name: string) => read(`docs/brand/${name}.svg`);
/** A drawing as a PNG of that width, drawn at that size and not enlarged. With a height it stands in the middle of it. */
const png = async (svg: string, width: number, height?: number) => {
    const { width: own = width } = await sharp(Buffer.from(svg)).metadata();
    return sharp(Buffer.from(svg), { density: (72 * width) / own }).resize({ width, height, fit: "contain", background: "#0000" }).png({ compressionLevel: 9 }).toBuffer();
};
const centred = (picture: Buffer, width: number, height: number, background: string) =>
    sharp({ create: { width, height, channels: 4, background } }).composite([{ input: picture }]).png({ compressionLevel: 9 }).toBuffer();

/** The small drawing up to 48 px, the full one above. */
async function ico(sizes: number[]) {
    const pictures = await Promise.all(sizes.map((size) => png(drawing(size > 48 ? "tile" : "favicon"), size)));
    const head = Buffer.alloc(6 + 16 * sizes.length);
    head.writeUInt16LE(1, 2);
    head.writeUInt16LE(sizes.length, 4);
    let offset = head.length;
    pictures.forEach((p, i) => {
        const entry = 6 + 16 * i, size = (sizes[i] ?? 0) % 256; // 0 is 256
        head.writeUInt8(size, entry);
        head.writeUInt8(size, entry + 1);
        head.writeUInt16LE(1, entry + 4);
        head.writeUInt16LE(32, entry + 6);
        head.writeUInt32LE(p.length, entry + 8);
        head.writeUInt32LE(offset, entry + 12);
        offset += p.length;
    });
    return Buffer.concat([head, ...pictures]);
}

for (const dir of ["website/public", "desktop/frontend/public"]) copyFileSync(at("docs/brand/favicon.svg"), at(`${dir}/favicon.svg`));
writeFileSync(at("desktop/frontend/public/favicon.ico"), await ico([16, 32, 48]));
writeFileSync(at("desktop/build/windows/icon.ico"), await ico([16, 24, 32, 48, 64, 128, 256]));
// macOS shows icons with this margin.
writeFileSync(at("desktop/build/appicon.png"), await centred(await png(drawing("tile"), 824), 1024, 1024, "#0000"));
// For the PDF reports and the mails, on white.
writeFileSync(at("internal/pdfbook/logo.png"), await png(drawing("mark"), 160, 160));
writeFileSync(at("internal/alerts/mail/mark.png"), await png(drawing("mark"), 56, 56));
// What a chat shows for a link to the website. The Chinese one needs Noto Sans CJK SC on this machine.
for (const [lang, end, font] of [["en", "", "Geist Medium"], ["zh", "-zh", "Noto Sans CJK SC Medium"]] as const) {
    const { slogan: words } = load(read(`website/src/i18n/landing.${lang}.yaml`)) as { slogan: string };
    const fontfile = lang === "en" ? path.join(WEB, "node_modules/geist/dist/fonts/geist-sans/Geist-Medium.ttf") : undefined;
    const slogan = await sharp({ text: { text: `<span foreground="#ededed">${words}</span>`, font: `${font} 48`, dpi: 72, rgba: true, ...(fontfile && { fontfile }) } }).png().toBuffer({ resolveWithObject: true });
    const picture = sharp({ create: { width: 1200, height: 630, channels: 4, background: "#0a0a0a" } }).composite([
        { input: await png(drawing("wordmark-on-dark"), 640), left: 280, top: 210 },
        { input: slogan.data, left: Math.round((1200 - slogan.info.width) / 2), top: 385 },
    ]);
    writeFileSync(at(`website/public/social${end}.png`), await picture.png({ compressionLevel: 9 }).toBuffer());
}
