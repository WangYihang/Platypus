import type { Page } from "@/layout/nav";

// What the texts and the menu read while they load: this file may import
// nothing but types, as an import of either would be a circle.

/** The files of its texts by language and namespace: "en-US/sample". "zh-CN/details"
 *  has groups of forms besides those of locales/zh-CN/details.json. */
export const texts: Record<string, () => Promise<object>> = {};

/** Lines of the menu of the administrators. */
export const adminNav: readonly Page[] = [];
