// Cloudflare runs this beside the static files. It redirects the old address and starts the daily build.
import { SITE } from "./site.config.ts";

// Released programs link to it, so it stays. Previews have other names below execve.workers.dev.
const OLD_HOST = "platypus.execve.workers.dev";

interface Env { ASSETS: { fetch(request: Request): Promise<Response> }; DEPLOY_HOOK_URL?: string }

/** Asks Cloudflare for a new build. Whoever has the address can start builds, so it is in no log and no error. */
export async function rebuild(hook: string | undefined) {
    if (!hook) { console.log("DEPLOY_HOOK_URL is not set, so there is no daily build"); return; }
    // What fetch throws can name the address.
    const answer = await fetch(hook, { method: "POST", signal: AbortSignal.timeout(30_000) }).catch(() => null);
    // An error, so that the run counts as failed in Cloudflare's list.
    if (!answer?.ok) throw new Error(`The deploy hook ${answer ? `answered ${answer.status}` : "did not answer"}`);
}

export default {
    // Only addresses that end in a slash come here, by run_worker_first in wrangler.jsonc.
    fetch(request: Request, env: Env) {
        const { hostname, pathname, search } = new URL(request.url);
        return hostname === OLD_HOST ? Response.redirect(SITE + pathname + search, 301) : env.ASSETS.fetch(request);
    },
    scheduled: (_event: unknown, env: Env) => rebuild(env.DEPLOY_HOOK_URL),
};
