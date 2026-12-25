import type { NotifyEvent } from "@/lib/notify";
import type * as closing from "@/lib/terminalClose";

import { opened } from "../api/drop";
import { shellOpened } from "../api/activities";
import { record } from "../api/recordings";
import { SERVER } from "../api/server";
import { Session } from "../shell/session";
import type { Host } from "../world/host";
import { notInDemo } from "../texts";
import { world } from "../world/current";
import { now } from "../world/time";
import { hostByID } from "../world/world";

/** The server's end of a socket: what it does with a message, and when the page closes it. */
interface End {
    message?: (data: Uint8Array) => void;
    close: () => void;
}

const encoder = new TextEncoder();
const decoder = new TextDecoder();

/** How often the hosts tell something new, as often as one of so many does. */
const NEWS_MS = 5000;

/** Only its type comes from the app, which must not load before this. */
const CHANGED: (typeof NotifyEvent)["HostsChanged"] = "hosts.changed";
const SHELL_FAILED: (typeof closing)["SHELL_FAILED"] = "shell_failed: ";

/** Says that the hosts of a project changed. What the visitor changes itself is DemoFrame's part. */
function news(send: (data: string) => void): End {
    const timer = setInterval(() => {
        for (const { id } of world.projects) send(JSON.stringify({ type: CHANGED, data: { project_id: id } }));
    }, NEWS_MS);
    return { close: () => clearInterval(timer) };
}

// The first byte of a message; App.web.ts has the protocol.
const [INPUT, SIZE, SHELL, SHARE] = [0x30, 0x31, 0x34, 0x37];

function terminal(host: Host, send: (data: ArrayBuffer) => void, end: () => void): End {
    let session: Session | undefined;
    const frame = (kind: number, text: string) => send(Uint8Array.from([kind, ...encoder.encode(text)]).buffer);
    let ended: (() => void) | undefined;
    const resize = (columns: number, rows: number) => {
        if (session) return session.resize(columns);
        frame(SHELL, host.kind.shell);
        const [recording, closed] = [record(host, columns, rows), shellOpened(host, world.visitor, now())];
        ended = () => {
            place.closed();
            recording.end();
            closed(now());
            ended = undefined;
        };
        const show = (text: string) => {
            recording.output(text);
            frame(INPUT, text);
        };
        session = new Session(host, columns, show, end);
        const place = opened(host, session);
        frame(SHARE, JSON.stringify({ id: place.id }));
    };
    return {
        message(data) {
            const text = decoder.decode(data.subarray(1));
            if (data[0] === SIZE) {
                const size = JSON.parse(text) as { Columns: number; Rows: number };
                resize(size.Columns, size.Rows);
            } else if (data[0] === INPUT) session?.input(text);
        },
        close: () => {
            session?.close();
            ended?.();
        },
    };
}

/** A WebSocket whose other end is in this page. */
export class DemoSocket extends EventTarget {
    static readonly CONNECTING = 0;
    static readonly OPEN = 1;
    static readonly CLOSING = 2;
    static readonly CLOSED = 3;

    readyState = DemoSocket.CONNECTING;
    binaryType: BinaryType = "blob";
    readonly bufferedAmount = 0;
    readonly extensions = "";
    readonly protocol: string;
    private end?: End;

    constructor(
        readonly url: string,
        protocols: string | string[] = [],
    ) {
        super();
        this.protocol = [protocols].flat()[0] ?? "";
        queueMicrotask(() => this.open());
    }

    private open() {
        if (this.readyState !== DemoSocket.CONNECTING) return;
        const { origin, pathname, searchParams } = new URL(this.url);
        // Nobody else is there to look on, so it says nothing.
        const owner = /\/shared\/[^/]+\/owner\/ws$/.test(pathname);
        const host = hostByID(/\/agents\/([^/]+)\/terminal\/ws$/.exec(pathname)?.[1]);
        const send = (data: ArrayBuffer | string) => this.readyState === DemoSocket.OPEN && this.dispatchEvent(new MessageEvent("message", { data }));
        if (origin !== SERVER.replace("http", "ws") || (pathname !== "/notify" && !owner && !host?.online)) {
            this.dispatchEvent(new Event("error"));
            this.close(1006);
            return;
        }
        this.readyState = DemoSocket.OPEN;
        if (owner) {
            this.end = { close: () => {} };
            this.dispatchEvent(new Event("open"));
            return;
        }
        if (searchParams.has("container")) {
            // The hosts have containers, but nothing to run in them.
            this.end = { close: () => {} };
            this.dispatchEvent(new Event("open"));
            // Once the page listens.
            setTimeout(() => this.close(4000, `${SHELL_FAILED}${notInDemo()}`));
            return;
        }
        this.end = pathname === "/notify" ? news(send) : terminal(host!, send, () => this.close());
        this.dispatchEvent(new Event("open"));
    }

    send(data: string | ArrayBufferView | ArrayBuffer) {
        const bytes = typeof data === "string" ? encoder.encode(data) : data instanceof ArrayBuffer ? new Uint8Array(data) : new Uint8Array(data.buffer, data.byteOffset, data.byteLength);
        // Never within the call, as with a real one.
        const copy = bytes.slice();
        queueMicrotask(() => this.end?.message?.(copy));
    }

    close(code = 1000, reason = "") {
        if (this.readyState === DemoSocket.CLOSED) return;
        this.readyState = DemoSocket.CLOSED;
        this.end?.close();
        queueMicrotask(() => this.dispatchEvent(new CloseEvent("close", { code, reason, wasClean: code === 1000 })));
    }
}
