// The address the site is served from. No domain is chosen yet, so the draft
// builds for the local preview; set SITE_URL for any other place.
export const SITE = (process.env.SITE_URL ?? "http://localhost:4321").replace(/\/$/, "");
export const REPOSITORY = "https://github.com/WangYihang/Platypus";
export const RELEASE = "v2.0.0-rc.1";
