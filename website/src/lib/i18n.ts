// The pages that exist in Chinese as well. Everything else is English only,
// and the middleware marks links from Chinese pages to it. A guide is translated
// when it is in docs/zh, of the tree or of a release.
import { slugOf } from "../../../desktop/frontend/src/lib/guideText.ts";
import { has, translatedIn, versions } from "./guides.ts";

export const ZH = "zh-Hans";
export type Lang = "en" | typeof ZH;
export const TRANSLATED = ["/", "/features/", "/quickstart/", "/try/", "/platforms/", "/download/", "/plugins/", "/changelog/", "/sponsor/", "/v1/", "/404.html", ...versions.flatMap((v) => translatedIn(v).filter((f) => has(v, f)).map((f) => `/${v.path}/${slugOf(f)}/`))];
export const isTranslated = (url: string) => TRANSLATED.includes(url) || /^\/(plugins\/[\w.-]+|blog(\/[a-z0-9-]+)?|docs(\/v[\w.-]+)?\/api-reference(\/[a-z-]+)?)\/$/.test(url);
/** The address of an English page in a language, if it exists there. */
export const inLang = (lang: Lang, url: string) => (lang === ZH && isTranslated(url) ? `/zh${url}` : url);

/** The demo is one page for both languages, which opens in that of the link. */
export const demoIn = (lang: Lang) => `/demo/?lang=${lang === ZH ? "zh" : "en"}`;

/** A day such as "2026-07-31" in words. */
export const dayIn = (lang: Lang, day: string, month: "long" | "short" = "long") =>
    new Date(day).toLocaleDateString(lang === "en" ? "en-GB" : lang, { day: "numeric", month: lang === "en" ? month : "long", year: "numeric", timeZone: "UTC" });

/** The words around every page. */
const english = {
    skip: "Skip to the content", main: "Main", tabs: ["Overview", "Features", "Demo", "Quick start", "Compatibility", "Plugins", "Docs", "Download"],
    search: "Search", searchLabel: "Search the docs and plugins", searchHint: "Type to search. The index is part of this site.", found: "pages found", noIndex: "Search needs a full build: pnpm build.",
    copy: "Copy", copyWhat: " the command", copied: "Copied", film: "Play the video: {title}, {seconds} seconds", filmFailed: "The video could not be loaded.", filmAgain: "Try again", filmFile: "Open the file",
    foot: ["Platypus is free software under the LGPL. No trackers on this site.", "Source", "Changelog", "Sponsor", "Report a vulnerability", "Version 1"], blog: "Blog",
    docs: "Docs", docsTitle: "Platypus docs", menu: "Docs menu", toc: "On this page", related: "Related", correction: "Correction to this page", turn: "Next and previous page", previous: "Previous", next: "Next", onGitHub: "This page on GitHub", codeLanguage: "Language of the code",
};
const chinese = {
    skip: "跳至正文", main: "主导航", tabs: ["概览", "功能", "在线演示", "快速开始", "兼容性", "插件", "文档", "下载"],
    search: "搜索", searchLabel: "搜索文档和插件", searchHint: "请输入关键词。中文页面优先显示，仅有英文版的页面标有“英文”。", found: "个页面", english: "英文", noIndex: "搜索需要完整构建：pnpm build。",
    copy: "复制", copyWhat: "命令", copied: "已复制", film: "播放视频：{title}，{seconds} 秒", filmFailed: "视频无法加载。", filmAgain: "重试", filmFile: "打开视频文件",
    foot: ["Platypus 是自由软件，采用 LGPL 许可证。本站没有跟踪代码。", "源代码", "更新日志", "赞助", "报告安全漏洞", "1.x 版本"], blog: "博客",
    docs: "文档", docsTitle: "Platypus 文档", menu: "文档目录", toc: "本页内容", related: "相关", correction: "本页更正", turn: "上一页和下一页", previous: "上一页", next: "下一页", onGitHub: "在 GitHub 上查看本页", codeLanguage: "代码语言", videos: "视频", allVideos: "全部视频",
    note: "本页对应 main 分支，部分内容尚未包含在已发布的版本中。", outdated: { before: "英文版有更新。本页翻译自 {date} 的英文版，", link: "查看英文版", after: "。" }, others: "以下文档仅有英文版",
};
// What only a Chinese page says is optional; the rest has to be there in both.
type Words = typeof english & Partial<typeof chinese>;
const words: Record<Lang, Words> = { en: english, [ZH]: chinese };
/** The language of a page by its address without the base, with its words. */
export const langOf = (path: string): Lang => (path.startsWith("/zh/") ? ZH : "en");
export const ui = (lang: Lang) => words[lang];
