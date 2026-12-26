// Makes the guides under Help from docs/. Which ones, and in what order, is in
// website/data/docs.yaml, for the website and for this.
import { existsSync, readFileSync, statSync } from "node:fs";
import path from "node:path";
import { load } from "js-yaml";

import { type Heading, headingsOf, joined, mapLinks, slugOf } from "../../src/lib/guideText.ts";
import { websiteURL } from "../../src/lib/siteLinks.ts";
import { type Guide, type GuideGroup, REPOSITORY } from "./types.ts";

type Lang = Guide["lang"];
interface Source {
    /** Below docs/: "zh/alerts.md". */
    path: string;
    lang: Lang;
    text: string;
    headings: Heading[];
}

// It has no file in docs/, so a guide has its whole address.
const REFERENCE = `${websiteURL("en-US")}docs/api-reference/`;

export const LIST = "website/data/docs.yaml";
/** The guides of an edition, in its own docs/: groups as in LIST. A group with a title that is there gets them at its end. */
export const EDITION_LIST = "docs/sidebar.yaml";

type Sidebar = { title: string; zh: string; pages: string[] }[];

/** The guides in a language, with the English text of those that lack it; own is the folder above the docs/ of an edition. */
export function prepareGuides(root: string, lang: Lang, own?: string): { groups: GuideGroup[]; pictures: string[] } {
    const listed = (file: string) => (load(readFileSync(file, "utf8")) as { sidebar: Sidebar }).sidebar;
    const sidebar = listed(path.join(root, LIST));
    const ofEdition = own ? listed(path.join(own, EDITION_LIST)) : [];
    for (const group of ofEdition) {
        const same = sidebar.find((g) => g.title === group.title);
        if (same) same.pages = [...same.pages, ...group.pages];
        else sidebar.push(group);
    }
    const added = new Set(ofEdition.flatMap((group) => group.pages));
    const files = sidebar.flatMap((group) => group.pages);
    const find = (file: string) => docsFile(root, file, own);
    const english = new Map(files.map((file) => [file, read(find(file)!, file, "en")]));
    const shown = new Map([...english].map(([file, en]) => [file, lang === "zh" && find(`zh/${file}`) ? read(find(`zh/${file}`)!, `zh/${file}`, "zh") : en]));
    const pictures = new Set<string>();

    const target = (link: string, from: Source): string => {
        if (link.startsWith(REFERENCE)) return `/help/api-reference/${link.slice(REFERENCE.length)}`.replace(/\/(?=#|$)/, "");
        if (/^([a-z]+:|\/)/i.test(link)) return link;
        const [name = "", hash = ""] = link.split("#");
        const file = name ? path.posix.join(path.posix.dirname(from.path), name) : from.path;
        const guide = file.replace(/^zh\//, "");
        const en = english.get(guide);
        if (en) {
            const id = hash && englishId(decodeURIComponent(hash), file === guide ? en : shown.get(guide), en);
            // The title is the top of the page.
            return `/help/${slugOf(guide)}${id && id !== en.headings[0]?.id ? `#${id}` : ""}`;
        }
        if (/\.(webp|png|svg)$/.test(file)) {
            // A Chinese page shows the Chinese picture, if there is one.
            const picture = find(file) ? file : guide;
            pictures.add(picture);
            return picture;
        }
        const inRepository = path.posix.join("docs", file);
        const at = path.join(root, inRepository);
        const kind = existsSync(at) && statSync(at).isDirectory() ? "tree" : "blob";
        return `${REPOSITORY}${kind}/${inRepository}${hash && `#${hash}`}`;
    };

    const guide = (file: string): Guide => {
        const from = shown.get(file)!;
        const en = english.get(file)!;
        return {
            slug: slugOf(file),
            title: from.headings[0]?.text ?? file,
            lang: from.lang,
            ...(added.has(file) && { ofEdition: true }),
            headings: from.headings.slice(1).map((h) => ({ ...h, id: englishId(h.id, from, en) })),
            text: mapLinks(from.text.replace(/^[^]*?^# .+\n+/m, ""), (link) => target(link, from)),
        };
    };
    const groups = sidebar.map((group) => ({ title: lang === "zh" ? group.zh : group.title, guides: group.pages.map(guide) }));
    return { groups, pictures: [...pictures] };
}

/** Where a file of docs/ is, if there is one. */
export const docsFile = (root: string, file: string, own?: string): string | undefined =>
    [own, root].flatMap((dir) => (dir ? path.join(dir, "docs", file) : [])).find((at) => existsSync(at));

function read(at: string, file: string, lang: Lang): Source {
    const raw = readFileSync(at, "utf8").replaceAll("\r\n", "\n");
    const text = lang === "zh" ? joined(raw) : raw;
    return { path: file, lang, text, headings: headingsOf(text) };
}

// A translation with other headings than the English text keeps its own ids, as on the website.
function englishId(id: string, own: Source | undefined, en: Source): string {
    const depths = (source: Source) => source.headings.map((h) => h.depth).join();
    if (!own || own === en || depths(own) !== depths(en)) return id;
    return en.headings[own.headings.findIndex((h) => h.id === id)]?.id ?? id;
}
