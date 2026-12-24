import type { Language } from "@/i18n";

// The same address as SITE in website/site.config.ts.
const WEBSITE = "https://platypus.execve.workers.dev";
export const GITHUB_URL = "https://github.com/WangYihang/Platypus";
export const NEW_ISSUE_URL = `${GITHUB_URL}/issues/new/choose`;

export const websiteURL = (lang: Language) => `${WEBSITE}${lang === "zh-CN" ? "/zh/" : "/"}`;
// There is no page at /docs/: the website's own Docs tab leads here as well.
export const websiteDocsURL = (lang: Language) => `${websiteURL(lang)}docs/install/`;

// Links into the project documentation on GitHub, used where the UI
// points users at a guide rather than explaining it inline.
const DOCS = `${GITHUB_URL}/blob/main/docs`;
export const WEBHOOK_DOCS_URL = `${DOCS}/alert-webhook.md`;
export const BACKUP_DOCS_URL = `${DOCS}/backup.md`;
export const UPGRADE_DOCS_URL = `${DOCS}/upgrading.md`;
export const MCP_DOCS_URL = `${DOCS}/mcp.md`;
export const MARKETPLACE_DOCS_URL = `${DOCS}/plugins/USERS.md#setting-up-a-marketplace`;
export const RC1_AGENTS_DOCS_URL = `${DOCS}/upgrading.md#agents-of-v200-rc1`;
export const ACCESS_JSON_DOCS_URL = `${DOCS}/api.md#tokens-for-chosen-projects`;
export const ROLE_JSON_DOCS_URL = `${DOCS}/permissions.md#roles-as-json`;
