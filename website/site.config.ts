// The address the site is served from, with the path if there is one. SITE_URL
// overrides it in a build. worker.ts reads this file too, and there is no process there.
export const SITE = (globalThis.process?.env.SITE_URL || "https://platypus.overflow.host").replace(/\/$/, "");
export const BASE = new URL(SITE).pathname.replace(/\/$/, "");
// The films (data/films.yaml). MEDIA_URL is for a preview with local files.
export const MEDIA = (globalThis.process?.env.MEDIA_URL || "https://media.overflow.host/platypus").replace(/\/$/, "");
// The player of the films, with the reactions of the visitors: the server that has the script keeps them too.
// PLAYER_URL is for a preview.
export const PLAYER = globalThis.process?.env.PLAYER_URL || "https://video.overflow.host/v1/teevy.js";
export const REPOSITORY = "https://github.com/WangYihang/Platypus";
export const RELEASE = "v2.14.0";
