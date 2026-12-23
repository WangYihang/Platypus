// The pages that exist in Chinese as well. Everything else is English only,
// and the middleware marks links from Chinese pages to it.
import { readFileSync } from "node:fs";
import path from "node:path";
import { load } from "js-yaml";

export const ZH = "zh-Hans";
export const TRANSLATED = ["/", "/quickstart/", "/try/", "/download/", "/docs/install/", "/docs/quickstart/", "/changelog/", "/sponsor/"];
/** The address of an English page in a language, if it exists there. */
export const inLang = (lang, url) => (lang === ZH && TRANSLATED.includes(url) ? `/zh${url}` : url);

const file = (lang) => path.join(process.cwd(), `src/i18n/landing.${lang === ZH ? "zh" : "en"}.yaml`);
/** The words of the first page, with the names in braces filled in. */
export function landing(lang, values) {
    const fill = (v) =>
        typeof v === "string" ? v.replace(/\{(\w+)\}/g, (_, k) => values[k] ?? fail(k))
        : Array.isArray(v) ? v.map(fill)
        : Object.fromEntries(Object.entries(v).map(([k, x]) => [k, fill(x)]));
    const fail = (k) => { throw new Error(`landing: {${k}} has no value`); };
    const words = load(readFileSync(file(lang), "utf8"));
    values.next = `<span class="badge info">${words.next}</span>`;
    return fill(words);
}

/** The words around every page. */
const words = {
    en: {
        skip: "Skip to the content", main: "Main", tabs: ["Overview", "Quick start", "Platforms", "Plugins", "Docs", "Download"],
        search: "Search", searchLabel: "Search the docs and plugins", searchHint: "Type to search. The index is part of this site.", found: "pages found", noIndex: "Search needs a full build: pnpm build.",
        copy: "Copy", copyWhat: " the command", copied: "Copied",
        foot: ["Platypus is free software under the LGPL. No trackers on this site.", "Source", "Changelog", "Sponsor", "Report a vulnerability", "Version 1"],
        docs: "Docs", docsTitle: "Platypus docs", menu: "Docs menu", toc: "On this page", turn: "Next and previous page", previous: "Previous", next: "Next", onGitHub: "This page on GitHub",
    },
    [ZH]: {
        skip: "跳到正文", main: "主导航", tabs: ["概览", "快速开始", "平台", "插件", "文档", "下载"],
        search: "搜索", searchLabel: "搜索英文文档和插件", searchHint: "请输入英文关键词，搜索结果也是英文页面。", found: "个页面", noIndex: "搜索需要完整构建：pnpm build。",
        copy: "复制", copyWhat: "命令", copied: "已复制",
        foot: ["Platypus 是自由软件，采用 LGPL 许可证。本站没有跟踪代码。", "源代码", "更新日志", "赞助", "报告安全漏洞", "第 1 版"],
        docs: "文档", docsTitle: "Platypus 文档", menu: "文档目录", toc: "本页内容", turn: "上一页和下一页", previous: "上一页", next: "下一页", onGitHub: "在 GitHub 上查看本页",
        note: "本页对应 main 分支，部分内容还没有包含在已发布的版本里。", others: "以下文档只有英文版",
    },
};
/** The language of a page by its address without the base, with its words. */
export const langOf = (path) => (path.startsWith("/zh/") ? ZH : "en");
export const ui = (lang) => words[lang];
