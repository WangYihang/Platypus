// The page shows before its fonts are there: on a slow line they would hold
// up its code and data. Until then style.css has the system's Arial and
// Courier in the size of Geist, so that nothing moves when they change.

import sans from "../../node_modules/geist/dist/fonts/geist-sans/Geist-Variable.woff2";
import mono from "../../node_modules/geist/dist/fonts/geist-mono/GeistMono-Variable.woff2";
import type { QueryClient } from "@tanstack/react-query";

const FONTS = { Geist: sans, "Geist Mono": mono };
type Family = keyof typeof FONTS;

const loading = new Map<Family, Promise<boolean>>();

/** Loads a font, once, and says whether it can be used now. What measures
 *  text itself has to measure again then. */
export function loadFont(family: Family): Promise<boolean> {
    let font = loading.get(family);
    if (!font) {
        font = add(family);
        loading.set(family, font);
    }
    return font;
}

async function add(family: Family): Promise<boolean> {
    if (typeof FontFace === "undefined") return false;
    try {
        const face = new FontFace(family, `url("${FONTS[family]}") format("woff2")`, { weight: "100 900" });
        document.fonts.add(await face.load());
        return true;
    } catch {
        // The page stays readable without it.
        return false;
    }
}

const QUIET_CHECK_MS = 200;
const LATEST_MS = 10_000;

/** Loads the fonts once the page has its code and data; at once where the
 *  browser has the files from an earlier visit. pageCode is the code of
 *  the page that is open. */
export async function loadFonts(client: QueryClient, pageCode: () => Promise<unknown>) {
    if (!fromCache()) await Promise.race([sleep(LATEST_MS), quiet(client, pageCode)]);
    void loadFont("Geist");
    void loadFont("Geist Mono");
}

async function quiet(client: QueryClient, pageCode: () => Promise<unknown>) {
    do {
        await pageCode();
        await sleep(QUIET_CHECK_MS);
    } while (client.isFetching() > 0);
}

const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

// Whether this code came without the network, and so the fonts can too.
function fromCache(): boolean {
    const [self] = performance.getEntriesByName(import.meta.url) as PerformanceResourceTiming[];
    return self?.transferSize === 0;
}
