import { readFileSync } from "node:fs";

import { clock } from "../src/clock.ts";
import { Client, type Request } from "../src/index.ts";
import { Answer } from "../src/api/transport.ts";
import { ConnectionFailed } from "../src/errors.ts";

/** An answer as in sdk/cases.json and sdk/calls.json. */
export interface Said {
    status?: number;
    headers?: Record<string, string>;
    body?: unknown;
    text?: string;
    retry_after?: string;
    /** No answer. */
    broken?: boolean;
    /** It breaks after the text. */
    cut?: boolean;
}

export interface Asked {
    do: string;
    headers?: Record<string, string>;
    body?: unknown;
}

export const readCases = <T>(name: string): T[] => JSON.parse(readFileSync(new URL(`../../${name}`, import.meta.url), "utf8")) as T[];

/** A server that gives one answer after the other, and keeps the requests and the pauses. */
export class Fake {
    answers: Said[];
    projects: object[] = [{ id: "p1", name: "prod", slug: "prod" }];
    requests: Asked[] = [];
    pauses: number[] = [];
    last: Request | undefined;
    readonly client: Client;

    constructor(answers: Said[] = [], project = "p1") {
        this.answers = [...answers];
        clock.sleep = async (seconds) => void this.pauses.push(seconds);
        this.client = new Client({ address: "https://platypus.test/", token: "pat_x", project, transport: (r) => this.#answer(r) });
    }

    async #answer(r: Request): Promise<Answer> {
        this.last = r;
        if (r.path === "/api/v1/projects") return said({ status: 200, body: { projects: this.projects } });
        const asked: Asked = { do: `${r.method} ${inOrder(r.path)}` };
        const headers = Object.entries(r.headers).filter(([name]) => name === "Range" || name === "X-Transfer-Id");
        if (headers.length > 0) asked.headers = Object.fromEntries(headers);
        if (r.body !== undefined) asked.body = typeof r.body === "string" ? JSON.parse(r.body) : Buffer.from(r.body).toString("latin1");
        this.requests.push(asked);
        const answer = this.answers.shift();
        if (!answer) throw new Error(`the case has no answer for ${asked.do}`);
        if (answer.broken) throw new ConnectionFailed("reset");
        return said(answer);
    }
}

function said({ status = 0, headers = {}, body, text, retry_after, cut }: Said): Answer {
    const lower = Object.entries({ ...headers, ...(retry_after && { "Retry-After": retry_after }) }).map(([k, v]) => [k.toLowerCase(), v]);
    async function* chunks() {
        yield Buffer.from(text ?? (body === undefined ? "" : JSON.stringify(body)));
        if (cut) throw new Error("reset");
    }
    return new Answer(status, Object.fromEntries(lower), chunks());
}

/** The path of a request, with its questions in one order. */
export function inOrder(path: string): string {
    const url = new URL(path, "https://platypus.test");
    url.searchParams.sort();
    return url.pathname + url.search;
}
