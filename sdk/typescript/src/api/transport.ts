import * as http from "node:http";
import * as https from "node:https";
import type { TLSSocket } from "node:tls";

import { ConnectionFailed } from "../errors.ts";

/** One HTTP request. The path has the questions too. */
export interface Request {
    method: string;
    path: string;
    headers: Record<string, string>;
    body?: string | Uint8Array | undefined;
}

export type Transport = (request: Request) => Promise<Answer>;

/** Such as a stream of Node. */
export type Body = AsyncIterable<Uint8Array> & { destroy?(): unknown };

/** An answer whose body is not read yet: `for await (const chunk of answer)`, or bytes(). */
export class Answer {
    readonly status: number;
    /** By name in lower case. */
    readonly headers: Readonly<Record<string, string | string[] | undefined>>;
    readonly #body: Body;

    constructor(status: number, headers: Answer["headers"], body: Body) {
        this.status = status;
        this.headers = headers;
        this.#body = body;
    }

    header(name: string): string | undefined {
        const value = this.headers[name];
        return Array.isArray(value) ? value[0] : value;
    }

    async *[Symbol.asyncIterator](): AsyncGenerator<Uint8Array> {
        const chunks = this.#body[Symbol.asyncIterator]();
        try {
            for (;;) {
                const next = await chunks.next().catch((e: unknown) => {
                    throw new ConnectionFailed(`the connection broke: ${messageOf(e)}`, { cause: e });
                });
                if (next.done) return;
                yield next.value;
            }
        } finally {
            await chunks.return?.(); // closes the connection if there is more
        }
    }

    /** Drops what is not read. */
    close(): void {
        this.#body.destroy?.();
    }

    async bytes(): Promise<Uint8Array> {
        const chunks: Uint8Array[] = [];
        for await (const chunk of this) chunks.push(chunk);
        return Buffer.concat(chunks);
    }

    async text(): Promise<string> {
        return new TextDecoder().decode(await this.bytes());
    }
}

/**
 * Sends with node:https. fetch can neither take the certificate authority of one
 * server, nor wait longer than 5 minutes for an answer, as a command may need.
 * It follows no redirect: the token must not go there.
 */
export function nodeTransport(address: URL, ca: string | undefined, timeout: number): Transport {
    const { request } = address.protocol === "https:" ? https : http;
    const agent = agentFor(address, ca);
    return ({ method, path, headers, body }) =>
        new Promise((resolve, reject) => {
            const sent = request(
                {
                    host: address.hostname.replace(/^\[|\]$/g, ""),
                    port: address.port || undefined,
                    path: pathBelow(address, path),
                    method,
                    headers: body === undefined ? headers : { ...headers, "Content-Length": Buffer.byteLength(body) },
                    agent,
                    timeout: timeout * 1000,
                },
                (res) => resolve(new Answer(res.statusCode ?? 0, res.headers, res)),
            );
            sent.on("timeout", () => sent.destroy(new Error(`nothing came for ${timeout} seconds`)));
            sent.on("error", (e) => {
                const untrusted = (sent.socket as TLSSocket | null)?.authorizationError;
                reject(untrusted ? new Untrusted(messageOf(e), { cause: e }) : new ConnectionFailed(messageOf(e), { cause: e }));
            });
            sent.end(body);
        });
}

export function agentFor(address: URL, ca: string | undefined): http.Agent {
    const { Agent } = address.protocol === "https:" ? https : http;
    // Node 22.21, 24.5 and newer use the proxy of the environment; older ones ignore it.
    const proxy = isThisComputer(address.hostname) ? {} : { proxyEnv: process.env };
    return new Agent({ keepAlive: true, ca, ...proxy });
}

export const pathBelow = (address: URL, path: string) => address.pathname.replace(/\/+$/, "") + path;

/** The certificate is not trusted: trying again does not help. */
export class Untrusted extends ConnectionFailed {}

export function isThisComputer(host: string): boolean {
    return host === "localhost" || host === "[::1]" || /^127\.\d+\.\d+\.\d+$/.test(host);
}

// An AggregateError, from several addresses of one name, has no text.
export const messageOf = (e: unknown): string => (e instanceof Error ? e.message || ("code" in e ? String(e.code) : e.name) : String(e));
