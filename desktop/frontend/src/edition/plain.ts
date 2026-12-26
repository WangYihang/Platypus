import type { Page } from "@/layout/nav";

// What the texts and the menu read while they load: this file may import
// nothing but types, as an import of either would be a circle.

/** The files of its texts by language and namespace: "en-US/sample". */
export const texts: Record<string, () => Promise<object>> = {};

/** Lines of the menu of the administrators. */
export const adminNav: readonly Page[] = [];
