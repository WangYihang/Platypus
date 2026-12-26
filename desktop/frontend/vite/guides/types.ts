import type { Heading } from "../../src/lib/guideText.ts";

export interface Guide {
    /** Its address below /help/. */
    slug: string;
    title: string;
    /** Another than that of the UI where there is no translation. */
    lang: "en" | "zh";
    /** The website does not have it. */
    ofEdition?: true;
    /** Those below the title, in the order of the text. The ids are the English ones in every language. */
    headings: Heading[];
    /** Markdown without the title. Its links are /help/…, or REPOSITORY and a path; its pictures are keys of `pictures`. */
    text: string;
}

export interface GuideGroup {
    title: string;
    guides: Guide[];
}

/** Below docs/, with the size it is shown in. */
export type Pictures = Record<string, { src: string; width: number; height: number }>;

/** Starts a link to a file on GitHub: the page puts the version in its place. */
export const REPOSITORY = "/@repository/";
