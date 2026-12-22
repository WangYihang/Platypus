// The address the site is served from, with the path if there is one. This is
// the only place to change when a domain is chosen. SITE_URL overrides it.
export const SITE = (process.env.SITE_URL ?? "https://wangyihang.github.io/Platypus").replace(/\/$/, "");
export const BASE = new URL(SITE).pathname.replace(/\/$/, "");
export const REPOSITORY = "https://github.com/WangYihang/Platypus";
export const RELEASE = "v2.0.0-rc.1";
