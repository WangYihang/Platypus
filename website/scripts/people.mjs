#!/usr/bin/env node
// The contributors, the sponsors and who wrote the comments, for the first page,
// the sponsor page and the README. The build asks GitHub and Open Collective, and writes .people.json
// and the pictures in public/people/, so that a visitor's browser asks nobody
// else. When one of the two does not answer, it takes the copy in data/.
//
//   node scripts/people.mjs --save    writes data/people.json and data/people/
//
// Names, links and pictures are written by strangers. data/people.yaml corrects
// them, and has the sponsors from elsewhere. The levels are in sponsors.mjs.
import { copyFileSync, existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { load } from "js-yaml";
import sharp from "sharp";
import { github, inTime } from "./github.mjs";
import { LEVELS, backers, ranked } from "./sponsors.mjs";

const WEB = fileURLToPath(new URL("..", import.meta.url));
const SAVED = path.join(WEB, "data/people.json"), SAVED_PICTURES = path.join(WEB, "data/people");
const LOGOS = path.join(WEB, "data/logos");
// The only two places a picture comes from.
const PICTURES = ["avatars.githubusercontent.com", "images.opencollective.com"];
const LIMIT = 5_000_000;

/** A name on one line, without characters that are invisible or turn the text around, or "". */
export const cleanName = (name) => [...String(name ?? "").replace(/[\p{C}\p{Z}\s]+/gu, " ").trim()].slice(0, 60).join("").trim();

/** An https address, or null. */
export function cleanLink(link) {
    const url = typeof link === "string" && link.length <= 300 && URL.canParse(link) ? new URL(link) : null;
    return url?.protocol === "https:" && !url.username && !url.password ? url.href : null;
}

/** The address of a picture, or null. Open Collective gives one to everybody; only with a hash in it there is a picture. */
export function imageFrom(link) {
    const url = cleanLink(link), { host, pathname } = url ? new URL(url) : {};
    return PICTURES.includes(host) && (host !== PICTURES[1] || /^\/[\w-]+\/[0-9a-f]{6,}\//.test(pathname)) ? url : null;
}

/** The people in GitHub's answer, without bots, in its order. */
export function contributors(answer) {
    // A full page may have another one after it, which nobody asked for.
    if (!Array.isArray(answer)) throw new Error("not a list in the answer");
    if (answer.length === 100) throw new Error("more than one page in the answer");
    const people = answer.filter((p) => p.type === "User" && /^[\w-]{1,40}$/.test(p.login) && Number.isSafeInteger(p.id))
        .map((p) => ({ key: `github:${p.login}`, id: `github-${p.id}`, name: p.login, link: `https://github.com/${p.login}`, source: imageFrom(p.avatar_url) }));
    if (!people.length) throw new Error("nobody in the answer");
    return people;
}

/** Who wrote the comments on the first page. GitHub serves the picture of an account by its number. */
export const commenters = (comments) => comments.map(({ by, user, name }) => {
    if (!/^[\w-]{1,40}$/.test(by) || !Number.isSafeInteger(user)) throw new Error(`data/comments.yaml: ${by} needs a login and the number of the account`);
    return { key: `github:${by}`, id: `github-${user}`, name: cleanName(name) || by, link: `https://github.com/${by}`, source: `https://avatars.githubusercontent.com/u/${user}?s=192` };
});

const text = (day) => (day instanceof Date ? day.toISOString().slice(0, 10) : String(day));

/** The people as data/people.yaml wants them, with the sponsors it adds. */
export function corrected(people, changes) {
    const of = Object.fromEntries(Object.entries(changes ?? {}).map(([k, v]) => [k.toLowerCase(), v]));
    return people.flatMap((p) => {
        const c = of[p.key.toLowerCase()] ?? {};
        if (c.leave_out) return [];
        const name = c.name === undefined ? p.name : cleanName(c.name), bare = !name;
        return [{
            ...p, name,
            link: bare || c.link === false ? null : c.link ? cleanLink(c.link) : p.link,
            ...(bare || c.picture === false ? { source: null, picture: null } : {}),
            ...(c.logo && !bare ? { logo: c.logo } : {}),
            ...(c.level === undefined ? {} : { set: until(c, p.key) }),
        }];
    });
}
function until({ level, until }, who) {
    if (![...LEVELS, 0].includes(level) || !/^\d{4}-\d\d-\d\d$/.test(text(until))) throw new Error(`data/people.yaml: ${who} needs a level (100, 25, 5 or 0) and a day "until"`);
    return { level, until: text(until) };
}
export const added = (sponsors) => (sponsors ?? []).map((s) => {
    if (!/^[\w-]+$/.test(s.id ?? "") || !cleanName(s.name)) throw new Error("data/people.yaml: a sponsor needs an id, of letters, digits and -, and a name");
    return { key: `by-hand:${s.id}`, id: `by-hand-${s.id}`, name: cleanName(s.name), link: cleanLink(s.link), source: null, logo: s.logo, periods: [], set: until(s, s.id) };
});

// Only these are read. SVG is a program of its own, and the others are rare.
const FORMATS = ["jpeg", "png", "gif", "webp"];
const looksRaster = (b) => b.subarray(0, 3).equals(Buffer.from([0xff, 0xd8, 0xff])) || b.subarray(0, 8).equals(Buffer.from("\x89PNG\r\n\x1a\n", "latin1"))
    || /^GIF8[79]a/.test(b.toString("latin1", 0, 6)) || /^RIFF.{4}WEBP/s.test(b.toString("latin1", 0, 12));

/** A new, small WebP made from the picture, or an error. Logos keep their shape. */
export async function smaller(bytes, logo) {
    if (!looksRaster(bytes)) throw new Error("not a JPEG, PNG, GIF or WebP");
    const source = sharp(bytes, { limitInputPixels: 25_000_000 });
    if (!FORMATS.includes((await source.metadata()).format)) throw new Error("not a JPEG, PNG, GIF or WebP");
    const small = source.rotate().resize(logo ? { width: 480, height: 192, fit: "inside", withoutEnlargement: true } : { width: 96, height: 96, fit: "cover" }).ensureAlpha();
    const { data, info } = await small.raw().toBuffer({ resolveWithObject: true });
    // A dark logo without a ground of its own would be lost on this dark site.
    let clear = 0, solid = 0, light = 0;
    for (let i = 0; i < data.length; i += 4) {
        const alpha = data[i + 3] / 255;
        if (alpha < 0.5) clear++;
        solid += alpha;
        light += alpha * (0.2126 * data[i] + 0.7152 * data[i + 1] + 0.0722 * data[i + 2]);
    }
    return { bytes: await sharp(data, { raw: info }).webp({ quality: 85 }).toBuffer(), width: info.width, height: info.height, light: Boolean(logo) && clear > info.width * info.height * 0.05 && light < 110 * solid };
}

async function fetched(url) {
    const answer = await fetch(url, { redirect: "error", signal: AbortSignal.timeout(10_000) });
    if (!answer.ok) throw new Error(`the server answered ${answer.status}`);
    const parts = [];
    let size = 0;
    for await (const part of answer.body) {
        size += part.length;
        if (size > LIMIT) throw new Error(`larger than ${LIMIT} bytes`);
        parts.push(part);
    }
    return Buffer.concat(parts);
}

const QUERY = `query ($offset: Int!) { account(slug: "platypus") { transactions(type: CREDIT, kind: [CONTRIBUTION, ADDED_FUNDS], limit: 1000, offset: $offset) {
    totalCount nodes { createdAt isRefund isRefunded isDisputed amount { valueInCents currency } order { legacyId status frequency } fromAccount { slug name isIncognito website imageUrl(height: 192, format: png) } }
} } }`;

/** Every payment to the project that Open Collective shows. */
async function payments() {
    const all = [];
    for (;;) {
        const { totalCount, nodes } = await inTime("Open Collective", async (signal) => {
            const answer = await fetch("https://api.opencollective.com/graphql/v2", { method: "POST", signal, headers: { "content-type": "application/json" }, body: JSON.stringify({ query: QUERY, variables: { offset: all.length } }) });
            if (!answer.ok) throw new Error(`Open Collective answered ${answer.status}`);
            const { data } = await answer.json();
            if (!Array.isArray(data?.account?.transactions?.nodes)) throw new Error("Open Collective gave no payments");
            return data.account.transactions;
        });
        all.push(...nodes);
        if (all.length >= totalCount || !nodes.length) return all;
    }
}

/** Asks both, writes the pictures into `dir` and gives the lists. */
async function people(dir, mayUseSaved) {
    const saved = existsSync(SAVED) ? JSON.parse(readFileSync(SAVED, "utf8")) : { contributors: [], sponsors: [], commenters: [] };
    const { changes, sponsors } = load(readFileSync(path.join(WEB, "data/people.yaml"), "utf8"));
    mkdirSync(dir, { recursive: true });
    const read = async (kind, ask, more, isLogo, from = "the web") => {
        let all;
        try { all = await ask(); } catch (e) {
            if (!mayUseSaved) throw e;
            // The saved sponsors by hand are in data/people.yaml as well.
            [all, from] = [saved[kind].filter((p) => !p.key.startsWith("by-hand:")), `the saved copy (${e.message})`];
        }
        const result = await Promise.all([...corrected(all, changes), ...more].map(async ({ source, logo, picture: known, ...p }) => {
            const file = `${p.id}.webp`;
            if (logo) {
                if (path.basename(logo) !== logo) throw new Error(`data/people.yaml: ${logo} is not in data/logos/`);
                const { bytes, ...picture } = await smaller(readFileSync(path.join(LOGOS, logo)), true);
                writeFileSync(path.join(dir, file), bytes);
                return { ...p, picture };
            }
            const keep = () => {
                const old = saved[kind].find((s) => s.id === p.id)?.picture, copy = path.join(SAVED_PICTURES, file);
                if (!old || !existsSync(copy)) return { ...p, picture: null };
                copyFileSync(copy, path.join(dir, file));
                return { ...p, picture: old };
            };
            // Only the saved copy knows its pictures already.
            if (known) return keep();
            if (!source) return { ...p, picture: null };
            try {
                const { bytes, ...picture } = await smaller(await inTime("The picture", () => fetched(source)), isLogo);
                writeFileSync(path.join(dir, file), bytes);
                return { ...p, picture };
            } catch (e) {
                if (!mayUseSaved) throw e;
                console.log(`people: ${p.id}: ${e.message}`);
                return keep();
            }
        }));
        console.log(`people: ${result.length} ${kind} from ${from}`);
        return result;
    };
    const [c, s, w] = await Promise.all([
        read("contributors", async () => contributors(await github("/contributors?per_page=100")), [], false),
        read("sponsors", async () => backers(await payments()), added(sponsors), true),
        read("commenters", () => commenters(load(readFileSync(path.join(WEB, "data/comments.yaml"), "utf8"))), [], false, "data/comments.yaml"),
    ]);
    return { contributors: c, sponsors: s, commenters: w };
}

/** One picture with all contributors, for the README, which can only show pictures. */
async function together(list, dir) {
    const files = list.filter((p) => p.picture).map((p) => path.join(dir, `${p.id}.webp`));
    const size = 64, step = 74, row = 12;
    const round = Buffer.from(`<svg width="${size}" height="${size}"><circle cx="${size / 2}" cy="${size / 2}" r="${size / 2}"/></svg>`);
    const circles = await Promise.all(files.map(async (f, i) => ({
        input: await sharp(f).resize(size, size).composite([{ input: round, blend: "dest-in" }]).png().toBuffer(), left: (i % row) * step, top: Math.floor(i / row) * step,
    })));
    if (!circles.length) return;
    const width = Math.min(files.length, row) * step - (step - size), height = Math.ceil(files.length / row) * step - (step - size);
    await sharp({ create: { width, height, channels: 4, background: "#0000" } }).composite(circles).png().toFile(path.join(dir, "contributors.png"));
}

/** Writes .people.json and public/people/ for the build. Never fails because of others. */
export async function preparePeople() {
    const dir = path.join(WEB, "public/people");
    rmSync(dir, { recursive: true, force: true });
    const all = await people(dir, true);
    await together(all.contributors, dir);
    all.sponsors = ranked(all.sponsors, new Date().toISOString().slice(0, 10)).map(({ key, periods, set, ...p }) => p);
    for (const p of all.sponsors) if (p.level !== null) console.log(`people: sponsor ${p.name || "without a name"}, level ${p.level}, ${p.link ?? "no link"}`);
    writeFileSync(path.join(WEB, ".people.json"), JSON.stringify(all, null, 2) + "\n");
}

if (process.argv[1] === fileURLToPath(import.meta.url) && process.argv.includes("--save")) {
    const dir = `${SAVED_PICTURES}.new`;
    rmSync(dir, { recursive: true, force: true });
    const all = await people(dir, false);
    rmSync(SAVED_PICTURES, { recursive: true, force: true });
    mkdirSync(SAVED_PICTURES);
    for (const p of [...all.contributors, ...all.sponsors, ...all.commenters]) if (p.picture) copyFileSync(path.join(dir, `${p.id}.webp`), path.join(SAVED_PICTURES, `${p.id}.webp`));
    rmSync(dir, { recursive: true });
    writeFileSync(SAVED, JSON.stringify(all, null, 2) + "\n");
    process.exit(0);
}
