import { useQuery } from "@tanstack/react-query";

import { useLanguage } from "@/i18n";

import { fetchWithin } from "./answer";
import type { Guide } from "./docsLinks";
import { guideURL } from "./guideLinks";
import { qk } from "./queryKeys";
import { defaultServerURL, getActiveServer, normaliseURL } from "./servers";

// Public, as a guide is also linked before anyone signed in.
async function getVersion(server: string): Promise<string> {
    return fetchWithin(`${normaliseURL(server)}/api/v1/version`, {}, async (r) => {
        if (!r.ok) throw new Error(`HTTP ${r.status}`);
        return ((await r.json()) as { version: string }).version;
    });
}

/** The address of a guide, in the language of the UI, for the version that
 *  the server runs. Until that is known, for main. */
export function useGuideURL(server = getActiveServer()?.url ?? defaultServerURL()): (guide: Guide, version?: string) => string {
    const lang = useLanguage();
    const { data } = useQuery({ queryKey: qk.serverVersion(server), queryFn: () => getVersion(server), staleTime: 3_600_000 });
    return (guide, version = data) => guideURL(guide, lang, version);
}
