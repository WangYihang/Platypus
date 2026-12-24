// Every link of the UI to the project. website/scripts/docs.test.ts looks up
// each guide in docs/, so this file imports nothing.
export const GITHUB_URL = "https://github.com/WangYihang/Platypus";
export const NEW_ISSUE_URL = `${GITHUB_URL}/issues/new/choose`;
// The same address as SITE in website/site.config.ts.
const WEBSITE = "https://platypus.execve.workers.dev";

/** The guides the UI links to: the page on the website, and a section by its English heading. */
export const GUIDES = {
    accessJSON: "api/#tokens-for-chosen-projects",
    backup: "backup/",
    install: "install/",
    marketplace: "plugins/users/#setting-up-a-marketplace",
    mcp: "mcp/",
    rc1Agents: "upgrading/#agents-of-v200-rc1",
    roleJSON: "permissions/#roles-as-json",
    upgrade: "upgrading/",
    webhook: "alert-webhook/",
} as const;
export type Guide = keyof typeof GUIDES;
type Lang = "en-US" | "zh-CN";

export const websiteURL = (lang: Lang) => `${WEBSITE}${lang === "zh-CN" ? "/zh/" : "/"}`;

/** Where the website has the docs of a version: one place for v2.1.0, its
 *  repairs and its release candidates; those of main for any other build. */
export function docsPath(version: string | undefined): string {
    const minor = /^(v\d+\.\d+)\.\d+(-rc\.\d+)?$/.exec(version ?? "")?.[1];
    return minor ? `docs/${minor}` : "docs";
}

export const guideURL = (guide: Guide, lang: Lang, version: string | undefined) => `${websiteURL(lang)}${docsPath(version)}/${GUIDES[guide]}`;
