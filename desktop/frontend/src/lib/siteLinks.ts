// The links of the first page to the project. Those to guides are in guideLinks.ts.
import type { Language } from "@/i18n";

export const GITHUB_URL = "https://github.com/WangYihang/Platypus";
export const NEW_ISSUE_URL = `${GITHUB_URL}/issues/new/choose`;
// The same address as SITE in website/site.config.ts.
const WEBSITE = "https://platypus.execve.workers.dev";

export const websiteURL = (lang: Language) => `${WEBSITE}${lang === "zh-CN" ? "/zh/" : "/"}`;
