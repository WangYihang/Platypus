import type { GuideGroup } from "../../../vite/guides/types";
import { sectionsOf } from "@/lib/guideText";

interface Section {
    to: string;
    guide: string;
    /** None for what comes before the first heading. */
    heading?: string;
    text: string;
    /** What is looked in, in lower case. */
    title: string;
    all: string;
}

export interface Hit extends Pick<Section, "to" | "guide" | "heading"> {
    excerpt: string;
}

const MOST = 30;
const BEFORE = 40;
const LENGTH = 160;

/** The sections of all guides, as they are searched. */
export const sections = (groups: readonly GuideGroup[]): Section[] =>
    groups.flatMap((group) => group.guides).flatMap((guide) =>
        sectionsOf(guide.text).map((markdown, i) => {
            const heading = guide.headings[i - 1];
            const text = plain(heading ? markdown.replace(/^.*\n?/, "") : markdown);
            const title = (heading?.text ?? guide.title).toLowerCase();
            return {
                to: `/help/${guide.slug}${heading ? `#${heading.id}` : ""}`,
                guide: guide.title,
                heading: heading?.text,
                text,
                title,
                all: `${guide.title}\n${title}\n${text}`.toLowerCase(),
            };
        }),
    );

/** The sections that have every word, those with all of them in the title first. */
export function search(all: readonly Section[], query: string): Hit[] {
    const words = query.toLowerCase().split(/\s+/).filter(Boolean);
    if (words.length === 0) return [];
    const found = all.filter((s) => words.every((w) => s.all.includes(w)));
    const named = (s: Section) => words.every((w) => s.title.includes(w));
    return [...found.filter(named), ...found.filter((s) => !named(s))]
        .slice(0, MOST)
        .map(({ to, guide, heading, text }) => ({ to, guide, heading, excerpt: excerpt(text, words) }));
}

function excerpt(text: string, words: string[]): string {
    const lower = text.toLowerCase();
    const at = Math.min(...words.map((w) => lower.indexOf(w)).filter((i) => i >= 0), text.length);
    const from = at === text.length || at < BEFORE ? 0 : at - BEFORE;
    return (from > 0 ? "…" : "") + text.slice(from, from + LENGTH) + (text.length > from + LENGTH ? "…" : "");
}

const plain = (markdown: string) =>
    markdown
        .replace(/!?\[([^\]]*)\]\([^)]*\)/g, "$1")
        .replace(/<!--[^]*?-->|<\/?a\b[^>]*>|^[ \t]*(```|~~~).*$/gm, "")
        .replace(/\|[ :|-]*-[ :|-]*\||[`*|]|^>/gm, " ")
        .replace(/\s+/g, " ")
        .trim();
