import { clock } from "../clock.ts";
import { ApiError, ConnectionFailed, fromAnswer, notPlatypus, PlatypusError } from "../errors.ts";
import { type Answer, isThisComputer, type Request, type Transport, Untrusted } from "./transport.ts";
import type { Open, Socket } from "./websocket.ts";

export type { Answer } from "./transport.ts";

/** What a generated operation sends. */
export interface Sent {
    body?: unknown;
    query?: object | undefined;
    /** Those of query that are headers. */
    headers?: string[];
}

/** A longer pause is left to the caller, as ApiError.retryAfter. */
const LONGEST_PAUSE = 60;

/** Sends the requests of the operations, and repeats what docs/api.md says may be tried again. */
export class Http {
    readonly #transport: Transport;
    readonly #open: Open | undefined;
    readonly #token: string;
    readonly #retries: number;

    constructor(transport: Transport, open: Open | undefined, token: string, retries: number) {
        this.#transport = transport;
        this.#open = open;
        this.#token = token;
        this.#retries = retries;
    }

    /** The answer if it is a success; its body is still to be read. */
    async send(method: string, path: string, sent: Sent = {}): Promise<Answer> {
        const request = this.#requestOf(method, path, sent);
        for (let attempt = 0; ; attempt++) {
            try {
                const answer = await this.#transport(request);
                if (answer.status >= 200 && answer.status <= 299) return answer;
                throw fromAnswer(answer.status, await answer.text(), answer.header("retry-after"));
            } catch (e) {
                const pause = pauseBefore(attempt, method, e);
                if (pause === undefined || attempt >= this.#retries) throw e;
                await clock.sleep(pause);
            }
        }
    }

    /** Opens a WebSocket. It is not tried again. */
    async open(path: string, query: object): Promise<Socket> {
        if (!this.#open) throw new PlatypusError("a client with a transport of its own opens no terminal");
        const request = this.#requestOf("GET", path, { query });
        return this.#open(request.path, request.headers);
    }

    #requestOf(method: string, path: string, sent: Sent): Request {
        const request = requestOf(method, path, sent);
        request.headers.Authorization = `Bearer ${this.#token}`;
        return request;
    }

    async json<T>(method: string, path: string, sent?: Sent): Promise<T> {
        const text = await (await this.send(method, path, sent)).text();
        let value: unknown;
        try {
            value = JSON.parse(text);
        } catch (e) {
            throw notPlatypus(String(e));
        }
        if (typeof value !== "object" || value === null) throw notPlatypus("no object");
        return value as T;
    }

    async none(method: string, path: string, sent?: Sent): Promise<void> {
        await (await this.send(method, path, sent)).bytes();
    }
}

function requestOf(method: string, path: string, { body, query = {}, headers: names = [] }: Sent): Request {
    const headers: Record<string, string> = { "User-Agent": "platypus-js" };
    const questions = new URLSearchParams();
    for (const [name, value] of Object.entries(query)) {
        if (value === undefined || value === null) continue;
        if (names.includes(name)) headers[name] = String(value);
        else for (const one of [value].flat()) questions.append(name, String(one));
    }
    if (questions.size > 0) path += `?${questions}`;
    if (body === undefined) return { method, path, headers };
    const file = body instanceof Uint8Array;
    headers["Content-Type"] = file ? "application/octet-stream" : "application/json";
    return { method, path, headers, body: file ? body : JSON.stringify(body) };
}

/** The pause before a call that failed is sent again; undefined if it must not be. */
function pauseBefore(attempt: number, method: string, error: unknown): number | undefined {
    const pause = 2 ** Math.min(attempt, 6);
    if (error instanceof ConnectionFailed) return method === "GET" && !(error instanceof Untrusted) ? pause : undefined;
    if (!(error instanceof ApiError) || !mayRepeat(method, error)) return undefined;
    const asked = error.retryAfter ?? pause;
    return asked <= LONGEST_PAUSE ? asked : undefined;
}

function mayRepeat(method: string, { code, status }: ApiError): boolean {
    if (code === undefined) return method === "GET" && [408, 429, 502, 503, 504].includes(status); // a proxy, while the server restarts
    return ["rate_limited", "unavailable", "host_preparing", "request_timeout"].includes(code); // the server did nothing
}

/**
 * Every page of a list. get asks for the page at cursor, which is undefined for
 * the first: `pages((cursor) => client.api.listUsers({ cursor }))`.
 */
export async function* pages<P extends { next_cursor?: string }>(get: (cursor: string | undefined) => Promise<P>): AsyncGenerator<P> {
    let cursor: string | undefined;
    do {
        const page: P = await get(cursor);
        yield page;
        cursor = page.next_cursor;
    } while (cursor);
}

/** Refuses to send the token where it could be read on the way. */
export function checkAddress(address: string): URL {
    const url = URL.canParse(address) ? new URL(address) : undefined;
    if (!url?.hostname || !["https:", "http:"].includes(url.protocol) || url.username || url.password || url.search || url.hash) {
        throw new PlatypusError("the address must look like https://platypus.example.com");
    }
    if (url.protocol === "http:" && !isThisComputer(url.hostname)) {
        throw new PlatypusError("the address must start with https://: the token would be readable on the way");
    }
    return url;
}
