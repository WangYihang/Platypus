// The pages that exist in Chinese as well. Everything else is English only,
// and the middleware marks links from Chinese pages to it. A guide is translated
// when it is in docs/zh.
import { readFileSync } from "node:fs";
import path from "node:path";
import { load } from "js-yaml";
import { published, slugOf, translated } from "./guides.mjs";

export const ZH = "zh-Hans";
export const TRANSLATED = ["/", "/features/", "/quickstart/", "/try/", "/platforms/", "/download/", "/plugins/", "/changelog/", "/sponsor/", "/usage-statistics/", "/v1/", "/404.html", ...translated.filter((f) => published.has(f)).map((f) => `/docs/${slugOf(f)}/`)];
export const isTranslated = (url) => TRANSLATED.includes(url) || /^\/plugins\/[\w.-]+\/$/.test(url);
/** The address of an English page in a language, if it exists there. */
export const inLang = (lang, url) => (lang === ZH && isTranslated(url) ? `/zh${url}` : url);

const file = (lang) => path.join(process.cwd(), `src/i18n/landing.${lang === ZH ? "zh" : "en"}.yaml`);
/** The words of the first page, with the names in braces filled in. */
export function landing(lang, values) {
    const fill = (v) =>
        typeof v === "string" ? v.replace(/\{(\w+)\}/g, (_, k) => values[k] ?? fail(k))
        : Array.isArray(v) ? v.map(fill)
        : Object.fromEntries(Object.entries(v).map(([k, x]) => [k, fill(x)]));
    const fail = (k) => { throw new Error(`landing: {${k}} has no value`); };
    return fill(load(readFileSync(file(lang), "utf8")));
}

/** The words around every page. */
const words = {
    en: {
        skip: "Skip to the content", main: "Main", tabs: ["Overview", "Features", "Quick start", "Compatibility", "Plugins", "Docs", "Download"],
        search: "Search", searchLabel: "Search the docs and plugins", searchHint: "Type to search. The index is part of this site.", found: "pages found", noIndex: "Search needs a full build: pnpm build.",
        copy: "Copy", copyWhat: " the command", copied: "Copied",
        foot: ["Platypus is free software under the LGPL. No trackers on this site.", "Source", "Changelog", "Sponsor", "Report a vulnerability", "Version 1", "Usage statistics"],
        docs: "Docs", docsTitle: "Platypus docs", menu: "Docs menu", toc: "On this page", turn: "Next and previous page", previous: "Previous", next: "Next", onGitHub: "This page on GitHub",
    },
    [ZH]: {
        skip: "跳到正文", main: "主导航", tabs: ["概览", "功能", "快速开始", "兼容性", "插件", "文档", "下载"],
        search: "搜索", searchLabel: "搜索文档和插件", searchHint: "请输入关键词。中文页面排在前面，只有英文版的页面标有“英文”。", found: "个页面", english: "英文", noIndex: "搜索需要完整构建：pnpm build。",
        copy: "复制", copyWhat: "命令", copied: "已复制",
        foot: ["Platypus 是自由软件，采用 LGPL 许可证。本站没有跟踪代码。", "源代码", "更新日志", "赞助", "报告安全漏洞", "第 1 版", "使用统计"],
        docs: "文档", docsTitle: "Platypus 文档", menu: "文档目录", toc: "本页内容", turn: "上一页和下一页", previous: "上一页", next: "下一页", onGitHub: "在 GitHub 上查看本页",
        note: "本页对应 main 分支，部分内容还没有包含在已发布的版本里。", outdated: ["英文版有更新。本页翻译自 {date} 的英文版，", "查看英文版", "。"], others: "以下文档只有英文版",
    },
};
/** The language of a page by its address without the base, with its words. */
export const langOf = (path) => (path.startsWith("/zh/") ? ZH : "en");
export const ui = (lang) => words[lang];
