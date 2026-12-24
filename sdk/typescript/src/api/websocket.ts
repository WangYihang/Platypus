import { WebSocket } from "ws";

import { ConnectionFailed, fromAnswer } from "../errors.ts";
import { agentFor, Answer, messageOf, pathBelow } from "./transport.ts";

/** Opens a WebSocket. */
export type Open = (path: string, headers: Record<string, string>) => Promise<Socket>;

/** The most that the server sends in one message is less. */
const LARGEST_MESSAGE = 1 << 20;
/** So many messages wait for the program; then the server has to. */
const WAITING = 64;

/** Opens them with ws: the WebSocket of Node takes no certificate authority. */
export function nodeOpen(address: URL, ca: string | undefined, timeout: number): Open {
    const agent = agentFor(address, ca);
    return (path, headers) =>
        new Promise((resolve, reject) => {
            const ws = new WebSocket(new URL(pathBelow(address, path), address), ["tty"], {
                agent, headers, handshakeTimeout: timeout * 1000, maxPayload: LARGEST_MESSAGE, perMessageDeflate: false,
            });
            const socket = new Socket(ws, timeout);
            ws.once("open", () => resolve(socket));
            ws.once("error", (e) => reject(new ConnectionFailed(messageOf(e), { cause: e })));
            ws.once("unexpected-response", (_, res) => {
                const answer = new Answer(res.statusCode ?? 0, res.headers, res);
                answer.text().then((text) => reject(fromAnswer(answer.status, text, answer.header("retry-after"))), reject);
            });
        });
}

/** The end of a WebSocket that said why it ends. */
export interface Closed {
    code: number;
    reason: string;
}

/** A WebSocket whose messages are read one after the other. */
export class Socket {
    readonly #ws: WebSocket;
    readonly #messages: Buffer[] = [];
    #end: Closed | ConnectionFailed | undefined;
    #error: unknown;
    #wake = () => {};

    /** @internal */
    constructor(ws: WebSocket, timeout: number) {
        this.#ws = ws;
        // The server pings every half a minute, so a quiet connection is a broken one.
        ws.once("upgrade", ({ socket }) => ws.once("open", () => {
            socket.setTimeout(timeout * 1000, () => {
                this.#error = new Error(`nothing came for ${timeout} seconds`);
                ws.terminate();
            });
        }));
        ws.on("message", (data) => {
            this.#messages.push(data as Buffer);
            if (this.#messages.length >= WAITING) ws.pause();
            this.#wake();
        });
        ws.on("error", (e) => (this.#error = e));
        ws.on("close", (code, reason) => {
            const broken = code === 1006; // nobody said why
            this.#end = broken ? new ConnectionFailed(this.#error ? messageOf(this.#error) : "the connection broke") : { code, reason: reason.toString() };
            this.#wake();
        });
    }

    /** The next message, or the end. For one caller at a time. */
    async read(): Promise<Buffer | Closed> {
        for (;;) {
            const message = this.#messages.shift();
            if (message) {
                if (this.#ws.isPaused && this.#messages.length < WAITING / 2) this.#ws.resume();
                return message;
            }
            if (this.#end instanceof ConnectionFailed) throw this.#end;
            if (this.#end) return this.#end;
            await new Promise<void>((resolve) => (this.#wake = resolve));
        }
    }

    /** Resolves once the message is on its way. */
    send(data: Uint8Array): Promise<void> {
        return new Promise((resolve, reject) => {
            this.#ws.send(data, (e) => (e ? reject(new ConnectionFailed(messageOf(e), { cause: e })) : resolve()));
        });
    }

    close(): void {
        this.#ws.terminate();
    }
}
