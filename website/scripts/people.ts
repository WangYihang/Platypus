#!/usr/bin/env node
// The contributors, the sponsors and who wrote the comments, for the first page,
// the sponsor page and the README. The build asks GitHub and Open Collective, and writes .people.json
// and the pictures in public/people/, so that a visitor's browser asks nobody
// else. When one of the two does not answer, it takes the copy in data/.
//
//   node scripts/people.ts --save    writes data/people.json and data/people/
//
// Names, links and pictures are written by strangers. data/people.yaml corrects
// them, and has the sponsors from elsewhere. The levels are in sponsors.ts.
import { copyFileSync, existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import path from "node:path";
import { z } from "astro/zod";
import sharp from "sharp";
import { REPOSITORY } from "../site.config.ts";
import { type Comment, Contributor, Person, type Picture, WEB, checked, readComments, readJson, readYaml } from "../src/lib/data.ts";
import { reason } from "../src/lib/util.ts";
import { github, inTime, writeJson } from "./github.ts";
import { LEVELS, type Payment, Payments, backers, ranked, yearsOf } from "./sponsors.ts";

const SAVED = "website/data/people.json", SAVED_PICTURES = path.join(WEB, "data/people");
const LOGOS = path.join(WEB, "data/logos");
// The only two places a picture comes from.
const PICTURES = ["avatars.githubusercontent.com", "images.opencollective.com"];
const LIMIT = 5_000_000;

/** The time a payment stands for, in cents a year. */
const Period = z.object({ from: z.string(), until: z.string(), yearly: z.number() });
export type Period = z.infer<typeof Period>;
/** A level by hand, up to and including a day. */
const Given = z.object({ level: z.number(), until: z.string() });
type Given = z.infer<typeof Given>;
/** Somebody as GitHub, Open Collective, a file of data/ or the saved copy has them. Only the copy knows its pictures. */
export interface Found { key: string; id: string; name: string; link: string | null; source?: string | null; logo?: string | undefined; picture?: Picture | null; since?: string | undefined; periods?: Period[]; set?: Given | undefined; commits?: number | undefined; first?: string | undefined; maintainer?: boolean | undefined }

const Saved = z.array(Contributor.extend({ key: z.string(), since: z.string().optional(), periods: z.array(Period).optional(), set: Given.optional() }));
const Copy = z.object({ contributors: Saved, sponsors: Saved, commenters: Saved });

const Level = z.object({ level: z.number().optional(), until: z.union([z.string(), z.date()]).optional() });
const Change = Level.extend({ leave_out: z.boolean().optional(), name: z.string().optional(), link: z.union([z.string(), z.literal(false)]).optional(), picture: z.literal(false).optional(), logo: z.string().optional(), maintainer: z.boolean().optional() });
const ByHand = Level.extend({ id: z.string(), name: z.string(), link: z.string().optional(), logo: z.string().optional() });
/** What data/people.yaml says. */
const Corrections = z.object({ changes: z.record(z.string(), Change).nullish(), sponsors: z.array(ByHand).nullish() });

/** A name on one line, without characters that are invisible or turn the text around, or "". */
export const cleanName = (name: unknown) => [...String(name ?? "").replace(/[\p{C}\p{Z}\s]+/gu, " ").trim()].slice(0, 60).join("").trim();

/** An https address, or null. */
export function cleanLink(link: unknown) {
    const url = typeof link === "string" && link.length <= 300 && URL.canParse(link) ? new URL(link) : null;
    return url?.protocol === "https:" && !url.username && !url.password ? url.href : null;
}

/** The address of a picture, or null. Open Collective gives one to everybody; only with a hash in it there is a picture. */
export function imageFrom(link: unknown) {
    const url = cleanLink(link);
    if (!url) return null;
    const { host, pathname } = new URL(url);
    return PICTURES.includes(host) && (host !== PICTURES[1] || /^\/[\w-]+\/[0-9a-f]{6,}\//.test(pathname)) ? url : null;
}

const Listed = z.object({ type: z.literal("User"), login: z.string().regex(/^[\w-]{1,40}$/), id: z.int(), avatar_url: z.unknown().optional(), contributions: z.int().positive().optional() });
/** The people in GitHub's answer, without bots, in its order. */
export function contributors(answer: unknown): Found[] {
    const list = checked(z.array(z.unknown()), answer, "the list of contributors");
    // A full page may have another one after it, which nobody asked for.
    if (list.length === 100) throw new Error("more than one page in the answer");
    const people = list.flatMap((p) => Listed.safeParse(p).data ?? [])
        .map((p) => ({ key: `github:${p.login}`, id: `github-${p.id}`, name: p.login, link: `${REPOSITORY}/commits?author=${p.login}`, source: imageFrom(p.avatar_url), commits: p.contributions }));
    if (!people.length) throw new Error("nobody in the answer");
    return people;
}

const Commits = z.array(z.object({ commit: z.object({ author: z.object({ date: z.string().regex(/^\d{4}-/) }) }) }));
/** The year of the first of `commits` commits, from GitHub's last page of them. Undefined when that page does not end where the number says. */
export function firstYear(answer: unknown, commits: number) {
    const list = checked(Commits, answer, "the list of commits");
    if (list.length !== ((commits - 1) % 100) + 1) return undefined;
    return list.map((c) => c.commit.author.date).sort()[0]?.slice(0, 4);
}

/** The year does not change, so GitHub is asked only about people who are not in the saved copy. Without an answer there is no year. */
async function withYears(people: Found[], saved: Found[]) {
    return Promise.all(people.map(async (p) => {
        const known = saved.find((s) => s.id === p.id)?.first;
        if (known || !p.commits) return { ...p, first: known };
        try {
            return { ...p, first: firstYear(await github(`/commits?author=${p.key.slice("github:".length)}&per_page=100&page=${Math.ceil(p.commits / 100)}`), p.commits) };
        } catch (e) { console.log(`people: the first commit of ${p.id}: ${reason(e)}`); return p; }
    }));
}

/** Who wrote the comments on the first page. GitHub serves the picture of an account by its number. */
export const commenters = (comments: Pick<Comment, "by" | "user" | "name">[]): Found[] => comments.map(({ by, user, name }) =>
    ({ key: `github:${by}`, id: `github-${user}`, name: cleanName(name) || by, link: `https://github.com/${by}`, source: `https://avatars.githubusercontent.com/u/${user}?s=192` }));

const text = (day: string | Date | undefined) => (day instanceof Date ? day.toISOString().slice(0, 10) : String(day));

/** The people as data/people.yaml wants them, with the sponsors it adds. */
export function corrected(people: Found[], changes: z.infer<typeof Corrections>["changes"]): Found[] {
    const of = new Map(Object.entries(changes ?? {}).map(([k, v]) => [k.toLowerCase(), v]));
    return people.flatMap((p) => {
        const c = of.get(p.key.toLowerCase()) ?? {};
        if (c.leave_out) return [];
        const name = c.name === undefined ? p.name : cleanName(c.name), bare = !name;
        return [{
            ...p, name,
            link: bare || c.link === false ? null : c.link ? cleanLink(c.link) : p.link,
            ...(bare || c.picture === false ? { source: null, picture: null } : {}),
            ...(c.maintainer ? { maintainer: true } : {}),
            ...(c.logo && !bare ? { logo: c.logo } : {}),
            ...(c.level === undefined ? {} : { set: until(c, p.key) }),
        }];
    });
}
function until({ level, until }: z.infer<typeof Level>, who: string): Given {
    if (level === undefined || ![...LEVELS, 0].includes(level) || !/^\d{4}-\d\d-\d\d$/.test(text(until))) throw new Error(`data/people.yaml: ${who} needs a level (100, 25, 5 or 0) and a day "until"`);
    return { level, until: text(until) };
}
export const added = (sponsors: z.infer<typeof Corrections>["sponsors"]): Found[] => (sponsors ?? []).map((s) => {
    if (!/^[\w-]+$/.test(s.id) || !cleanName(s.name)) throw new Error("data/people.yaml: a sponsor needs an id, of letters, digits and -, and a name");
    return { key: `by-hand:${s.id}`, id: `by-hand-${s.id}`, name: cleanName(s.name), link: cleanLink(s.link), source: null, logo: s.logo, periods: [], set: until(s, s.id) };
});

// Only these are read. SVG is a program of its own, and the others are rare.
const FORMATS = ["jpeg", "png", "gif", "webp"];
const looksRaster = (b: Buffer) => b.subarray(0, 3).equals(Buffer.from([0xff, 0xd8, 0xff])) || b.subarray(0, 8).equals(Buffer.from("\x89PNG\r\n\x1a\n", "latin1"))
    || /^GIF8[79]a/.test(b.toString("latin1", 0, 6)) || /^RIFF.{4}WEBP/s.test(b.toString("latin1", 0, 12));

/** A new, small WebP made from the picture, or an error. Logos keep their shape. */
export async function smaller(bytes: Buffer, logo: boolean): Promise<Picture & { bytes: Buffer }> {
    if (!looksRaster(bytes)) throw new Error("not a JPEG, PNG, GIF or WebP");
    const source = sharp(bytes, { limitInputPixels: 25_000_000 });
    if (!FORMATS.includes((await source.metadata()).format)) throw new Error("not a JPEG, PNG, GIF or WebP");
    const small = source.rotate().resize(logo ? { width: 480, height: 192, fit: "inside", withoutEnlargement: true } : { width: 96, height: 96, fit: "cover" }).ensureAlpha();
    const { data, info } = await small.raw().toBuffer({ resolveWithObject: true });
    // A dark logo without a ground of its own would be lost on this dark site.
    let clear = 0, solid = 0, light = 0;
    for (let i = 0; i < data.length; i += 4) {
        const [red = 0, green = 0, blue = 0, opaque = 0] = data.subarray(i, i + 4), alpha = opaque / 255;
        if (alpha < 0.5) clear++;
        solid += alpha;
        light += alpha * (0.2126 * red + 0.7152 * green + 0.0722 * blue);
    }
    return { bytes: await sharp(data, { raw: info }).webp({ quality: 85 }).toBuffer(), width: info.width, height: info.height, light: logo && clear > info.width * info.height * 0.05 && light < 110 * solid };
}

async function fetched(url: string) {
    const answer = await fetch(url, { redirect: "error", signal: AbortSignal.timeout(10_000) });
    if (!answer.ok) throw new Error(`the server answered ${answer.status}`);
    const parts: Uint8Array[] = [];
    let size = 0;
    for await (const part of answer.body ?? []) {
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
    const all: Payment[] = [];
    for (;;) {
        const { totalCount, nodes } = await inTime("Open Collective", async (signal) => {
            const answer = await fetch("https://api.opencollective.com/graphql/v2", { method: "POST", signal, headers: { "content-type": "application/json" }, body: JSON.stringify({ query: QUERY, variables: { offset: all.length } }) });
            if (!answer.ok) throw new Error(`Open Collective answered ${answer.status}`);
            return checked(Payments, await answer.json(), "the payments from Open Collective").data.account.transactions;
        });
        all.push(...nodes);
        if (all.length >= totalCount || !nodes.length) return all;
    }
}

/** Asks both, writes the pictures into `dir` and gives the lists. */
async function people(dir: string, mayUseSaved: boolean) {
    const saved = readJson(Copy, SAVED);
    const { changes, sponsors } = readYaml(Corrections, "website/data/people.yaml");
    mkdirSync(dir, { recursive: true });
    const read = async (kind: keyof typeof saved, ask: () => Found[] | Promise<Found[]>, more: Found[], isLogo: boolean, from = "the web") => {
        let all: Found[];
        try { all = await ask(); } catch (e) {
            if (!mayUseSaved) throw e;
            // The saved sponsors by hand are in data/people.yaml as well.
            all = saved[kind].filter((p) => !p.key.startsWith("by-hand:"));
            from = `the saved copy (${reason(e)})`;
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
                console.log(`people: ${p.id}: ${reason(e)}`);
                return keep();
            }
        }));
        console.log(`people: ${result.length} ${kind} from ${from}`);
        return result;
    };
    const [c, s, w] = await Promise.all([
        read("contributors", async () => withYears(contributors(await github("/contributors?per_page=100")), saved.contributors), [], false),
        read("sponsors", async () => backers(await payments()), added(sponsors), true),
        read("commenters", () => commenters(readComments()), [], false, "data/comments.yaml"),
    ]);
    return { contributors: c, sponsors: s, commenters: w };
}

/** One picture with all contributors, for the README, which can only show pictures. */
async function together(list: Pick<Person, "id" | "picture">[], dir: string) {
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
    const sponsors = ranked(all.sponsors, new Date().toISOString().slice(0, 10)).map(({ key: _key, since, periods, set: _set, ...p }) => ({ ...p, years: yearsOf({ since, periods }) }));
    for (const p of sponsors) if (p.level !== null) console.log(`people: sponsor ${p.name || "without a name"}, level ${p.level}, ${p.link ?? "no link"}`);
    writeJson("website/.people.json", { ...all, sponsors });
}

if (process.argv[1] === import.meta.filename && process.argv.includes("--save")) {
    const dir = `${SAVED_PICTURES}.new`;
    rmSync(dir, { recursive: true, force: true });
    const all = await people(dir, false);
    rmSync(SAVED_PICTURES, { recursive: true, force: true });
    mkdirSync(SAVED_PICTURES);
    for (const p of [...all.contributors, ...all.sponsors, ...all.commenters]) if (p.picture) copyFileSync(path.join(dir, `${p.id}.webp`), path.join(SAVED_PICTURES, `${p.id}.webp`));
    rmSync(dir, { recursive: true });
    writeJson(SAVED, all);
    process.exit(0);
}
