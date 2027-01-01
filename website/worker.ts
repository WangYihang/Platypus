// Cloudflare runs this beside the static files. It redirects the old address, reads the
// downloads of plugins once a day and then starts the daily build.
import { type Context, type CountEnv, PATH, count, forget, totals } from "./downloads.ts";
import { SITE } from "./site.config.ts";

// Released programs link to it, so it stays. Previews have other names below execve.workers.dev.
const OLD_HOST = "platypus.execve.workers.dev";

interface Env extends CountEnv { ASSETS: { fetch(request: Request): Promise<Response> }; DEPLOY_HOOK_URL?: string }

/** Asks Cloudflare for a new build. Whoever has the address can start builds, so it is in no log and no error. */
export async function rebuild(hook: string | undefined) {
    if (!hook) { console.log("DEPLOY_HOOK_URL is not set, so there is no daily build"); return; }
    // What fetch throws can name the address.
    const answer = await fetch(hook, { method: "POST", signal: AbortSignal.timeout(30_000) }).catch(() => null);
    // An error, so that the run counts as failed in Cloudflare's list.
    if (!answer?.ok) throw new Error(`The deploy hook ${answer ? `answered ${answer.status}` : "did not answer"}`);
}

/** First the count, so that the build has it. Whatever is wrong with the count, the build starts. */
export async function daily(env: Env, now: number) {
    const failed = await count(env, now).then(() => undefined, (e: unknown) => e instanceof Error ? e : new Error("The downloads were not counted"));
    await forget(env);
    if (failed) console.log(`downloads of plugins: ${failed.message}`);
    await rebuild(env.DEPLOY_HOOK_URL);
    // Now, so that the run counts as failed in Cloudflare's list.
    if (failed) throw failed;
}

export default {
    // Only PATH and addresses that end in a slash come here, by run_worker_first in wrangler.jsonc.
    async fetch(request: Request, env: Env, ctx: Context) {
        const { hostname, pathname, search } = new URL(request.url);
        if (pathname === PATH && request.method === "GET") return (await totals(env, ctx)) ?? env.ASSETS.fetch(request);
        return hostname === OLD_HOST ? Response.redirect(SITE + pathname + search, 301) : env.ASSETS.fetch(request);
    },
    scheduled: (_event: unknown, env: Env) => daily(env, Date.now()),
};
