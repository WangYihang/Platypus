import type { Socket } from "./api/websocket.ts";
import { notPlatypus, TerminalError } from "./errors.ts";

// The first byte of a message (open_terminal in the API).
const DATA = 0x30; // "0", both ways
const SIZE = 0x31;
const TRANSFER = 0x32; // both ways
const SHELL = 0x34;

const CHUNK = 128 << 10; // less than the server takes in one message
const SHELL_ENDED = /^exit:(-?\d+)$/;

/**
 * A shell on a host. Read what it prints with read, or
 * `for await (const text of terminal)`; the server waits while nobody does.
 */
export class Terminal {
    /** The program that started, such as /bin/bash. */
    readonly shell: string;
    /** Set once everything is read; -1 if a signal ended the shell. */
    exitCode: number | undefined;
    readonly #socket: Socket;
    // One character may be in two messages.
    readonly #decoder = new TextDecoder();

    private constructor(socket: Socket, shell: string) {
        this.#socket = socket;
        this.shell = shell;
    }

    /** @internal */
    static async start(socket: Socket, columns: number, rows: number): Promise<Terminal> {
        try {
            await socket.send(sizeMessage(columns, rows)); // the server waits for it
            for (;;) {
                const message = await nextMessage(socket);
                if (!(message instanceof Uint8Array)) throw new TerminalError(message.code, message.reason);
                if (message[0] === SHELL) return new Terminal(socket, message.toString("utf8", 1));
            }
        } catch (e) {
            socket.close();
            throw e;
        }
    }

    /** What came since, as soon as there is something; undefined after the shell has ended. */
    async read(): Promise<string | undefined> {
        while (this.exitCode === undefined) {
            const message = await nextMessage(this.#socket);
            if (!(message instanceof Uint8Array)) {
                const [, exitCode] = (message.code === 1000 && SHELL_ENDED.exec(message.reason)) || [];
                if (exitCode === undefined) throw new TerminalError(message.code, message.reason);
                this.exitCode = Number(exitCode);
                return this.#decoder.decode() || undefined;
            }
            if (message[0] === TRANSFER) await this.#cancelTransfer(message.toString("utf8", 1));
            const text = message[0] === DATA ? this.#decoder.decode(message.subarray(1), { stream: true }) : "";
            if (text) return text;
        }
        return undefined;
    }

    async *[Symbol.asyncIterator](): AsyncGenerator<string> {
        for (let text = await this.read(); text !== undefined; text = await this.read()) yield text;
    }

    /** Types text: "\r" is Enter and "\x03" is Ctrl-C. */
    async write(text: string | Uint8Array): Promise<void> {
        const data = Buffer.from(text as string);
        for (let at = 0; at < data.length; at += CHUNK) {
            await this.#socket.send(Buffer.concat([Buffer.of(DATA), data.subarray(at, at + CHUNK)]));
        }
    }

    /** Tells the shell another size. */
    async resize(columns: number, rows: number): Promise<void> {
        await this.#socket.send(sizeMessage(columns, rows));
    }

    /** Ends the shell if it still runs. */
    close(): void {
        this.#socket.close();
    }

    /** Answers the question of sz or rz, which would wait for ever: use upload and download. */
    async #cancelTransfer(question: string): Promise<void> {
        const { type, id } = JSON.parse(question) as { type?: string; id?: number };
        if (type === "offer" || type === "pick") await this.#socket.send(Buffer.from(`2${JSON.stringify({ type: "cancel", id })}`));
    }
}

async function nextMessage(socket: Socket) {
    const message = await socket.read();
    if (message instanceof Uint8Array && message.length === 0) throw notPlatypus("an empty message");
    return message;
}

const sizeMessage = (columns: number, rows: number) => Buffer.concat([Buffer.of(SIZE), Buffer.from(JSON.stringify({ columns, rows }))]);
