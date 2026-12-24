// Links to a guide or a section of it, as "inventory/access.md#ssh-audit" in
// data/docs.yaml and data/features.yaml, with the headings of the guide as their words.
import { getEntry, render } from "astro:content";
import { urlOf } from "./docs.ts";
import { main } from "./guides.ts";
import { type Lang, ZH } from "./i18n.ts";
import type { Version } from "./data.ts";

/** All that exist of a list. */
export const guideLinks = async (targets: string[], lang: Lang, v?: Version) => (await Promise.all(targets.map((x) => guideLink(x, lang, v)))).filter((x) => x !== undefined);

/** The address and the words of a link. A release may not have the guide yet; main must. */
async function guideLink(target: string, lang: Lang, v: Version = main): Promise<{ href: string; text: string } | undefined> {
    const [file = "", slug] = target.split("#");
    const page = (lang === ZH ? await getEntry("docs", `${v.id}/zh/${file}`) : undefined) ?? await getEntry("docs", `${v.id}/${file}`);
    const heading = page && slug && (await render(page)).headings.find((h) => h.slug === slug);
    if (!page || (slug && !heading)) {
        // A translation that is older than the English may lack the section.
        if (page && page.data.lang === ZH) return { href: urlOf(v, file), text: page.data.title };
        if (v.tag) return undefined;
        throw new Error(`${target}: docs/ has no such page or heading`);
    }
    // "Hosts: tags, usage, maps and bulk actions" is "Hosts" before the name of a section.
    const [short] = page.data.title.split(/: |：/);
    return { href: `${urlOf(v, file)}${slug ? `#${slug}` : ""}`, text: heading ? `${short}${lang === ZH ? "：" : ": "}${heading.text}` : page.data.title };
}
