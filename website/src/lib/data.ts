// Reads the files that the site is made from. Each is compared with a schema
// once, here, so that everything else can trust its type.
import { existsSync, readFileSync } from "node:fs";
import path from "node:path";
import { load } from "js-yaml";
import { z } from "astro/zod";
import { must, upTo } from "./util.ts";

// From the working directory (pnpm sets it): Astro moves this file when it bundles.
export const WEB = process.cwd();
export const REPO = path.resolve(WEB, "..");

const fits = <T>(schema: z.ZodType<T, T>, value: unknown): value is T => schema.safeParse(value).success;
/** The value itself when it fits the schema, with its keys in their order and those that the schema does not name. */
export function checked<T>(schema: z.ZodType<T, T>, value: unknown, what: string): T {
    if (fits(schema, value)) return value;
    const { error } = schema.safeParse(value);
    throw new Error(`${what}: ${error ? z.prettifyError(error) : "changed while it was read"}`);
}
export const parseYaml = <T>(schema: z.ZodType<T, T>, text: string, what: string): T => checked(schema, load(text), what);
export const parseJson = <T>(schema: z.ZodType<T, T>, text: string, what: string): T => checked(schema, JSON.parse(text), what);
/** `file` is a path from the root of the repository, or a whole one. */
export const read = (file: string): string => readFileSync(path.resolve(REPO, file), "utf8");
export const readYaml = <T>(schema: z.ZodType<T, T>, file: string): T => parseYaml(schema, read(file), file);
export const readJson = <T>(schema: z.ZodType<T, T>, file: string): T => parseJson(schema, read(file), file);

const texts = z.record(z.string(), z.string());

// ---- the systems, the features and the tests ----

const Os = z.enum(["linux", "darwin", "windows"]);
export type Os = z.infer<typeof Os>;

const Target = z.object({ id: z.string(), os: Os, name: z.string(), image: z.string().optional(), setup: z.string().optional(), lacks: z.array(z.string()).optional() });
export type Target = z.infer<typeof Target>;
const Architecture = z.object({ id: z.string(), platform: z.string().optional(), image: z.string(), setup: z.string() });
export const readPlatforms = () => readYaml(z.object({ targets: z.array(Target), architectures: z.array(Architecture) }), "website/data/platforms.yaml");

const Limit = z.object({ on: z.array(z.string()), status: z.literal("unsupported").optional(), text: z.string() });
export type Limit = z.infer<typeof Limit>;
const Feature = z.object({
    id: z.string(), title: z.string(), os: z.array(Os).optional(), check: z.string().optional(), needs: z.array(z.string()).optional(),
    reads: z.string().optional(), limits: z.array(Limit).optional(), impossible: Limit.optional(), guide: z.union([z.string(), z.array(z.string())]).optional(), part: z.string().optional(),
});
export type Feature = z.infer<typeof Feature>;
export const readFeatures = () => readYaml(z.object({ groups: z.array(z.object({ title: z.string(), features: z.array(Feature) })) }), "website/data/features.yaml").groups;

/** Where a test ran, and with what. */
const About = z.object({ environment: z.enum(["container", "vm", "host"]), arch: z.string(), date: z.string(), commit: z.string(), by: z.string() });
export type About = z.infer<typeof About>;
const Result = z.object({ result: z.enum(["pass", "fail", "skip"]), detail: z.string().optional(), version: z.string().optional() });
export type Result = z.infer<typeof Result>;
const Collection = z.object({ seconds: z.number(), peak_mb: z.number(), held_mb: z.number().optional() });
const Run = About.extend({ release: z.string(), image: z.string().optional(), emulated: z.boolean().optional(), collection: Collection.optional(), results: z.record(z.string(), Result) });
export type Run = z.infer<typeof Run>;
const Runs = z.record(z.string(), Run);
const Results = z.object({ runs: Runs, agents: Runs, programs: Runs });
export type Results = z.infer<typeof Results>;
/** What scripts/test-platforms.ts recorded. */
export const readResults = (file = "website/data/results.json"): Results =>
    existsSync(path.resolve(REPO, file)) ? readJson(Results, file) : { runs: {}, agents: {}, programs: {} };

export const SINCE = "website/data/since.json";
const Since = z.object({ releases: z.array(z.object({ tag: z.string(), date: z.string() })), features: z.record(z.string(), texts) });
export type Since = z.infer<typeof Since>;
export const readSince = () => readJson(Since, SINCE);

/** What a release builds: the programs, each with its targets as "linux_amd64". */
export const readBuilds = () => readYaml(z.object({ builds: z.array(z.object({ id: z.string(), targets: z.array(z.string()) })) }), ".goreleaser.yaml").builds;
export const targetsOf = (id: string) => must(readBuilds().find((b) => b.id === id), `${id} in .goreleaser.yaml`).targets;

// ---- the plugins ----

const Method = z.object({ name: z.string() });
/** One entry of the capability `commands`. */
const FixedCommand = z.object({ name: z.string(), program: z.array(z.string()), args: z.array(z.string()).optional(), user: z.string().optional(), timeout_seconds: z.number() });
export type FixedCommand = z.infer<typeof FixedCommand>;
/** What the site reads of a plugin.yaml; the rules for all of it are the agent's. */
export const Manifest = z.object({
    id: z.string(), name: z.string(), version: z.string(), description: z.string(), license: z.string(), homepage: z.string().optional(),
    author: z.object({ name: z.string() }), runtime: z.object({ entry: z.string(), os_targets: z.array(Os).optional() }),
    rpc: z.array(Method).nullish(), streams: z.array(Method).nullish(),
    capabilities: z.record(z.string(), z.union([z.boolean(), z.null(), z.record(z.string(), z.array(z.string())), z.array(FixedCommand)])).nullish(),
    signature: z.object({ key_id: z.union([z.string(), z.number()]), sig_file: z.string().optional() }),
    translations: z.record(z.string(), z.object({ name: z.string().optional(), description: z.string().optional() })).optional(),
});
export type Manifest = z.infer<typeof Manifest>;

export const PLUGIN_INDEX = "website/data/plugin-index.json";
/** What the site reads of the signed index; internal/pluginindex has all of it. */
const PluginIndex = z.object({ plugins: z.array(z.object({
    plugin_id: z.string(), version: z.string(), repository: z.string(), publisher_pubkey_b64: z.string(), tags: z.array(z.string()),
    manifest_sha256_hex: z.string(), wasm_sha256_hex: z.string(), signature_sha256_hex: z.string(),
})) });
export type PluginIndex = z.infer<typeof PluginIndex>;
/** Empty until the first one is signed. */
export const readPluginIndex = (): PluginIndex => (existsSync(path.resolve(REPO, PLUGIN_INDEX)) ? readJson(PluginIndex, PLUGIN_INDEX) : { plugins: [] });

const Probe = z.object({
    method: z.string().optional(), request: z.record(z.string(), z.unknown()).optional(), refresh: z.string().optional(), read: z.string().optional(),
    seed: z.string().optional(), expect: z.string(), contains: z.string().optional(),
});
export type Probe = z.infer<typeof Probe>;
/** The platforms.yaml next to the source of a plugin. */
export const PluginPlatforms = z.object({
    feature: z.union([z.string(), z.array(z.string())]).optional(), reads: z.string().optional(), needs: z.array(z.string()).optional(), optional: z.boolean().optional(),
    limits: z.array(Limit).optional(), probe: z.union([Probe, z.array(Probe)]).optional(),
});
export type PluginPlatforms = z.infer<typeof PluginPlatforms>;

/** The Chinese of the plugin directory. src/lib/directory.ts makes the English from the data. */
const Directory = z.object({
    status: z.object({ tested: z.string(), limited: z.string(), expected: z.string(), none: z.string() }), limits: z.record(z.string(), z.array(z.string())), needs: texts, records: texts,
    features: z.record(z.string(), z.object({ title: z.string(), reads: z.string().optional() })),
    plugins: z.record(z.string(), z.object({ name: z.string().optional(), reads: z.string().optional() })),
});
export type Directory = z.infer<typeof Directory>;
export const CHINESE_DIRECTORY = "website/src/i18n/directory.zh.yaml";
export const readChineseDirectory = () => readYaml(Directory, CHINESE_DIRECTORY);

// ---- the docs and the changelog ----

const Version = z.object({ id: z.string(), path: z.string(), tag: z.string().optional(), label: z.string(), note: z.string().optional() });
export type Version = z.infer<typeof Version>;
/** What is wrong in pages of a release, and the section of main that has it right. */
const Correction = z.object({ version: z.string(), pages: z.array(z.string()).min(1), en: z.string().min(1), zh: z.string().min(1), link: z.string(), in: z.string().optional() });
export type Correction = z.infer<typeof Correction>;
export const readDocs = () => readYaml(z.object({ versions: z.array(Version), corrections: z.array(Correction), sidebar: z.array(z.object({ title: z.string(), zh: z.string(), pages: z.array(z.string()) })), related: z.record(z.string(), z.array(z.string())) }), "website/data/docs.yaml");

/** "0:35 Title" as its second and its title. */
export function chapterOf(text: string) {
    const [, minutes, seconds, title = ""] = text.match(/^(\d+):([0-5]\d) (\S.*)$/) ?? [];
    return title && title === title.trim() && !title.includes("-->") ? { second: Number(minutes) * 60 + Number(seconds), title } : undefined;
}
const FilmText = z.strictObject({ file: z.string().regex(/^[a-z0-9-]+-v\d+\.mp4$/, "a name such as film-zh-v1.mp4"), seconds: z.int().positive(), title: z.string(), text: z.string(), only_listed: z.literal(true).optional(), chapters: z.array(z.string()).min(1).optional() }).superRefine(({ file, seconds, chapters = [] }, { addIssue }) => {
    // The name of the file says which film and which language it is.
    const wrong = (i: number, message: string) => addIssue({ code: "custom", path: ["chapters", i], message: `${file}: chapter "${chapters[i]}" ${message}` });
    let before = -1;
    for (const [i, text] of chapters.entries()) {
        const chapter = chapterOf(text);
        if (!chapter) { wrong(i, 'is not like "0:35 Title"'); continue; }
        if (i === 0 && chapter.second !== 0) wrong(i, "is the first and has to begin at 0:00");
        if (i > 0 && chapter.second <= before) wrong(i, "does not begin after the one before it");
        if (chapter.second >= seconds) wrong(i, `begins at the end of the film or later: it is ${seconds} seconds long`);
        before = chapter.second;
    }
});
const Film = z.strictObject({ id: z.string(), release: z.string().regex(/^v\d+\.\d+\.\d+$/), on: z.string(), more: z.string().optional(), replaced_by: z.string().optional(), en: FilmText.optional(), zh: FilmText.optional() });
export type Film = z.infer<typeof Film>;
export const Films = z.array(Film);
export const readFilms = () => readYaml(Films, "website/data/films.yaml");

/** Remembers the English text each translation was made from (scripts/zh.ts). */
export const RECORD = "website/src/i18n/zh.json";
const Translated = z.object({ hash: z.string(), date: z.string() });
const Remembered = z.record(z.string(), z.union([z.string(), Translated]));
export const readRecord = (root = REPO) => readJson(Remembered, path.join(root, RECORD));

export const PARTS = ["new", "upgrade", "breaking"] as const;
export type Part = (typeof PARTS)[number];
const Summary = z.object({ new: z.array(z.string()).optional(), upgrade: z.array(z.string()).optional(), breaking: z.array(z.string()).optional() });
export const CHANGELOG = "website/data/changelog.yaml";
export const readSummaries = () => readYaml(z.object({ versions: z.array(z.object({ heading: z.string(), slug: z.string().optional(), en: Summary.optional(), zh: Summary.optional() })) }), CHANGELOG).versions;

// ---- what the build asks others for: .<name>.json, and the saved copy in data/ ----

export const Release = z.object({ tag: z.string(), prerelease: z.boolean(), date: z.string(), files: z.array(z.object({ name: z.string(), size: z.number(), sha256: z.string() })) });
export type Release = z.infer<typeof Release>;
export const readRelease = () => readJson(Release, "website/.release.json");
/** The plugins of other people are on the site once there is a release whose servers can take them. */
export const directoryIsOpen = (newest = readRelease().tag) => upTo("v2.10.0", newest);

const some = z.number().positive();
export const Figures = z.object({ day: z.string(), stars: some, forks: some, downloads: some, downloads2: some, since: z.string().min(1) });
export type Figures = z.infer<typeof Figures>;
export const readFigures = () => readJson(Figures, "website/.figures.json");

/** Downloads of plugins: since when is counted, or null if nobody does, and how many each has. */
export const Downloads = z.object({ since: z.iso.date().nullable(), plugins: z.record(z.string(), z.int().positive()) });
export type Downloads = z.infer<typeof Downloads>;
export const readDownloads = () => readJson(Downloads, "website/.downloads.json");

export const Picture = z.object({ width: z.number(), height: z.number(), light: z.boolean() });
export type Picture = z.infer<typeof Picture>;
/** Somebody with a name and a picture on the site. */
export const Person = z.object({ id: z.string(), name: z.string(), link: z.string().nullable(), picture: Picture.nullable() });
export type Person = z.infer<typeof Person>;
/** The level is in US dollars a month, and null when it is over. The years are those of the first and the last payment. */
const Sponsor = Person.extend({ level: z.number().nullable(), years: z.tuple([z.string(), z.string()]).nullable() });
export type Sponsor = z.infer<typeof Sponsor>;
/** The commits on the branch main that GitHub knows to be theirs, and the year of the first one. */
export const Contributor = Person.extend({ commits: z.number().optional(), first: z.string().optional(), maintainer: z.boolean().optional() });
export type Contributor = z.infer<typeof Contributor>;
export const People = z.object({ contributors: z.array(Contributor), sponsors: z.array(Sponsor), commenters: z.array(Person) });
export type People = z.infer<typeof People>;
export const readPeople = () => readJson(People, "website/.people.json");

export const Comments = z.array(z.object({
    by: z.string().regex(/^[\w-]{1,40}$/, "no login"), user: z.int(), name: z.string().optional(), day: z.string(), in: z.string(), id: z.number(), lang: z.enum(["en", "zh"]),
    contributor: z.boolean().optional(), text: z.string(), en: z.string().optional(), zh: z.string().optional(),
}));
export type Comment = z.infer<typeof Comments>[number];
export const readComments = () => readYaml(Comments, "website/data/comments.yaml");
