import type { Code } from "@/lib/api/schema.gen";

import { notInDemo } from "../texts";
import { FileError } from "../world/files";
import { outside } from "../world/paths";
import type { Host } from "../world/host";
import { catchUp } from "../world/live";
import { now } from "../world/time";
import { fleet, hostByID } from "../world/world";

/** Where the made-up server is. Nothing is ever sent there. */
export const SERVER = "https://platypus.example.com";
/** What a display asks, of the server that its page is from. */
export const DISPLAY = "/api/v1/display";

export interface Call {
    method: string;
    path: string;
    /** What the pattern of the route names. */
    at: Record<string, string>;
    query: URLSearchParams;
    json: <T>() => Promise<T>;
    body: BodyInit | null | undefined;
    headers: Headers;
}

export type Answer = object | Response | undefined;
type Handler = (call: Call) => Answer | Promise<Answer>;
/** The method and path of a request, with :names, and what answers it. */
export type Routes = Record<string, Handler>;

/** An error as the server sends it. */
export class Refusal extends Error {
    constructor(
        readonly status: number,
        readonly code: Code,
        message: string,
        readonly more: object = {},
    ) {
        super(message);
    }
}

export const notFound = (what: string) => new Refusal(404, "not_found", `${what} not found`);

/** The host that a path names. */
export function hostOf({ at }: Call): Host {
    const host = hostByID(at.host);
    if (!host) throw notFound("host");
    return host;
}

/** The same, for what has to ask the agent. */
export function liveHost(call: Call): Host {
    const host = hostOf(call);
    if (!host.online) throw new Refusal(404, "offline", "agent is offline");
    return host;
}

export const P = "/api/v1/projects/:project";
export const HOST = `${P}/hosts/:host`;
export const AGENT = `${P}/agents/:host`;

interface Compiled {
    method: string;
    pattern: RegExp;
    handler: Handler;
}

const compile = ([route, handler]: [string, Handler]): Compiled => {
    const [method = "", path = ""] = route.split(" ");
    return { method, pattern: new RegExp(`^${path.replace(/:(\w+)/g, "(?<$1>[^/]+)")}$`), handler };
};

const json = (body: object, status = 200) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

function refuse(error: unknown): Response {
    if (error instanceof FileError) {
        const [status, code]: [number, Code] = error.code === "ENOENT" ? [404, "not_found"] : [400, error.code === "ENOSPC" ? "no_space" : "invalid_argument"];
        return json({ error: `${outside(error.path)}: ${error.message.toLowerCase()}`, code }, status);
    }
    if (error instanceof Refusal) return json({ error: error.message, code: error.code, ...error.more }, error.status);
    throw error;
}

/** A fetch that answers from these routes and never asks anybody. onUnknown hears of what no route is for. */
export function serve(routes: Routes, onUnknown: (request: string) => void = () => undefined): typeof fetch {
    const compiled = Object.entries(routes).map(compile);
    return async (input, init = {}) => {
        const url = new URL(input instanceof Request ? input.url : input, SERVER);
        const method = (init.method ?? "GET").toUpperCase();
        for (const route of compiled) {
            const match = route.method === method && (url.origin === SERVER || url.pathname === DISPLAY) ? route.pattern.exec(url.pathname) : null;
            if (!match) continue;
            const at = Object.fromEntries(Object.entries(match.groups ?? {}).map(([k, v]) => [k, decodeURIComponent(v)]));
            const call: Call = {
                method, path: url.pathname, at, query: url.searchParams, body: init.body, headers: new Headers(init.headers),
                json: () => new Response(init.body).json(),
            };
            catchUp(fleet, now());
            try {
                const answer = await route.handler(call);
                init.signal?.throwIfAborted();
                return answer instanceof Response ? answer : answer ? json(answer) : new Response(null, { status: 204 });
            } catch (e) {
                return refuse(e);
            }
        }
        onUnknown(`${method} ${url.pathname}`);
        return refuse(new Refusal(400, "unsupported", notInDemo()));
    };
}
