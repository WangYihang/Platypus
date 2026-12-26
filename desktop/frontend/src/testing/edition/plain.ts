import type { Page } from "@/layout/nav";

declare module "@/i18n/keys" {
    interface Texts {
        sample: typeof import("./en-US.json");
    }
}

export const texts: Record<string, () => Promise<object>> = {
    "en-US/sample": async () => (await import("./en-US.json")).default,
    "zh-CN/details": async () => ({ sample: [["the sample is late by %d days", "示例晚了 %s 天"]] }),
    "zh-CN/sample": async () => (await import("./zh-CN.json")).default,
};

export const adminNav: readonly Page[] = [{ path: "admin/sample", label: "sample:nav", needs: ["admin:settings"], keywords: "sample" }];
