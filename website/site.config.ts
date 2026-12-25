// The address the site is served from, with the path if there is one. SITE_URL
// overrides it in a build. worker.ts reads this file too, and there is no process there.
export const SITE = (globalThis.process?.env.SITE_URL || "https://platypus.overflow.host").replace(/\/$/, "");
export const BASE = new URL(SITE).pathname.replace(/\/$/, "");
export const REPOSITORY = "https://github.com/WangYihang/Platypus";
export const RELEASE = "v2.2.0";
