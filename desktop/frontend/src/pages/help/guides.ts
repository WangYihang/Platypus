import type { GuideGroup, Pictures } from "../../../vite/guides/types";
import type { Language } from "@/i18n";

export interface Guides {
    groups: readonly GuideGroup[];
    pictures: Pictures;
}

/** The guides of a language, a file of their own that is loaded when they are needed. */
export const loadGuides: Readonly<Record<Language, () => Promise<Guides>>> = {
    "en-US": () => import("virtual:guides/en"),
    "zh-CN": () => import("virtual:guides/zh"),
};
