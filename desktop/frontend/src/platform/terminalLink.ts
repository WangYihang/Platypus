import { closeTerminal } from "@/lib/api/terminals";
import { ApiError } from "@/lib/apiError";
import { authFetch, getSession } from "@/lib/auth";
import { foreignPage } from "@/lib/liveConnections";
import { wait } from "@/lib/retryWait";
import { ACCESS_ENDED, CONNECTION_LOST } from "@/lib/terminalClose";
import type { SendTransfer } from "@/terminal/transfer";
import { t } from "@/i18n";

import { emitEvent } from "./runtime.web";

// The terminal's WebSocket (internal/api/handler_terminal_v2.go), subprotocol "tty", with
// binary frames of an opcode and a payload:
//
//   '0' input, or output
//   '1' {columns,rows}, which must be the first frame: the server waits for it
//       before it starts the shell
//   '2' JSON about an rz or sz (terminal/transfer.ts)
//   '3' data of such a transfer
//   '4' the shell that started, once, before any output
//   '6' after it, the user of the host that it runs as, if the role names one
//   '7' {id}, with which this page finds the terminal again
//   '8' all that the terminal shows, in place of what was there: after coming back
//   '9' comes back as it is, to see whether the connection still works
//
// ?shell= picks the shell, else the server does. If it does not start, the socket closes
// with "shell_failed: …".
//
// The shell belongs to the server and goes on without the page (docs/design/terminal-stays.md):
// a connection that breaks is opened again, on /projects/…/terminals/<id>/ws.
//
// A browser cannot set Authorization here, so the token goes as a second subprotocol,
// "Bearer.<token>". The server answers only "tty".

const OP_INPUT = 0x30; // '0'
const OP_RESIZE = 0x31; // '1'
const OP_TRANSFER = 0x32; // '2'
const OP_FILE_DATA = 0x33; // '3'
const OP_SHELL = 0x34; // '4'
const OP_RECORDING = 0x35; // '5'
const OP_HOST_USER = 0x36; // '6'
const OP_SHARE = 0x37; // '7'
const OP_SCREEN = 0x38; // '8'
const OP_ALIVE = 0x39; // '9'

/** Another page has the terminal. */
const TAKEN = 4005;
/** The connection broke, or something between here and the server closed it. */
const BROKEN = [1001, 1005, 1006];
/** A connection that says nothing for so long after a question is dead. */
const ANSWER_MS = 2_000;
const CONNECT_MS = 10_000;
const RETRY_MS = [1_000, 2_000, 5_000, 10_000];

interface Link {
    termID: string;
    projectID: string;
    /** The server's ID of the terminal, once it is known. */
    id: string;
    ws?: WebSocket;
    /** The last size, the first thing that a new connection tells. */
    size?: string;
    /** Nothing more is wanted of it. */
    stop: AbortController;
    /** It is to end, once it is known which it is. */
    ending?: boolean;
    /** The next connection takes the terminal from another page. */
    take?: boolean;
    /** The connection was gone since the shell was last seen. */
    away?: boolean;
    /** Ends the wait of a page whose terminal another one has. */
    goOn?: () => void;
    heard?: () => void;
}

interface End {
    code: number;
    reason: string;
    opened: boolean;
}

const links = new Map<string, Link>();
let seq = 0;

// terminalWsPath is the terminal endpoint for an agent; shell "" (the
// default) sends no ?shell= so the server picks the usual one. container is
// the ID of the container to run it in, "" the host itself.
export function terminalWsPath(projectID: string, sessionHash: string, shell = "", container = ""): string {
    const path =
        "/api/v1/projects/" + encodeURIComponent(projectID) +
        "/agents/" + encodeURIComponent(sessionHash) + "/terminal/ws";
    const query = Object.entries({ shell, container }).flatMap(([name, value]) => (value ? `${name}=${encodeURIComponent(value)}` : []));
    return query.length ? `${path}?${query.join("&")}` : path;
}

/** The name of this page for the server, also after a reload. */
function pageName(): string {
    const KEY = "platypus.page";
    let name = sessionStorage.getItem(KEY);
    if (!name) sessionStorage.setItem(KEY, (name = Array.from(crypto.getRandomValues(new Uint8Array(9)), (b) => b.toString(36)).join("")));
    return name;
}

const attachPath = ({ projectID, id }: Link) => `/api/v1/projects/${encodeURIComponent(projectID)}/terminals/${encodeURIComponent(id)}/ws?page=${pageName()}`;

function newLink(projectID: string, id = "", take = false): Link {
    const link: Link = { termID: `t${++seq}`, projectID, id, take, away: id !== "", stop: new AbortController() };
    links.set(link.termID, link);
    return link;
}

/** Opens a new terminal. What it says comes as events with the ID that this resolves with. */
export async function OpenTerminal(projectID: string, sessionHash: string, shell = "", container = ""): Promise<string> {
    if (!getSession()) throw new Error(t("common:error.notConnected"));
    const link = newLink(projectID);
    const plain = terminalWsPath(projectID, sessionHash, shell, container);
    const path = `${plain}${plain.includes("?") ? "&" : "?"}keep=true&page=${pageName()}`;
    let opened = () => {};
    const isOpen = new Promise<void>((resolve) => (opened = resolve));
    const end = connect(link, path, opened);
    const failed = await Promise.race([isOpen, end]);
    if (failed) {
        links.delete(link.termID);
        throw await whyNotOpened(path);
    }
    void keepUp(link, end);
    return link.termID;
}

/** Comes back to a terminal that runs. take: also if another page has it. */
export function AttachTerminal(projectID: string, id: string, take: boolean): Promise<string> {
    const link = newLink(projectID, id, take);
    // After the caller listens to it.
    setTimeout(() => void keepUp(link));
    return Promise.resolve(link.termID);
}

/** Holds the connection of a terminal until its shell ends or nobody wants it. */
async function keepUp(link: Link, first?: Promise<End>): Promise<void> {
    const { termID, stop } = link;
    const unwatch = watch(link);
    try {
        let reason = await ended(link, first);
        // Whoever comes back finds out only now, and has not seen the last lines.
        if (link.away && reason.startsWith("exit:")) reason = CONNECTION_LOST;
        if (!stop.signal.aborted) emitEvent(`terminal:closed:${termID}`, reason);
    } catch (e) {
        if (!stop.signal.aborted) throw e;
    } finally {
        unwatch();
        links.delete(termID);
    }
}

async function ended(link: Link, connection?: Promise<End>): Promise<string> {
    const { termID, stop } = link;
    for (let failures = 0; ; ) {
        const { code, reason, opened } = await (connection ?? connect(link, attachPath(link) + (link.take ? "&take=true" : "")));
        connection = undefined;
        stop.signal.throwIfAborted();
        if (code !== TAKEN && !BROKEN.includes(code)) return reason;
        if (!link.id) return CONNECTION_LOST;
        link.away = true;
        if (code === TAKEN) {
            emitEvent(`terminal:elsewhere:${termID}`);
            await new Promise<void>((resolve, reject) => {
                link.goOn = resolve;
                stop.signal.addEventListener("abort", () => reject(stop.signal.reason as Error));
            });
            emitEvent(`terminal:away:${termID}`);
            continue;
        }
        emitEvent(`terminal:away:${termID}`);
        if (opened) failures = 0;
        else {
            const over = await whyGone(link);
            if (over) return over;
        }
        // Nobody looks at a page that is hidden: it waits until it is shown.
        await wait(document.visibilityState === "hidden" ? 2 ** 31 - 1 : RETRY_MS[Math.min(failures++, RETRY_MS.length - 1)]!, stop.signal);
    }
}

/** One connection, until it ends. */
function connect(link: Link, path: string, onOpen?: () => void): Promise<End> {
    const session = getSession();
    if (!session) return Promise.resolve({ code: 1000, reason: ACCESS_ENDED, opened: false });
    const ws = new WebSocket(session.serverURL.replace(/^http/, "ws") + path, ["tty", "Bearer." + session.sessionToken]);
    ws.binaryType = "arraybuffer";
    link.ws = ws;
    let opened = false;
    return new Promise((resolve) => {
        const end = (code: number, reason = "") => {
            clearTimeout(slow);
            if (link.ws === ws) link.ws = undefined;
            resolve({ code, reason, opened });
        };
        const drop = () => {
            end(1006);
            ws.close();
        };
        const slow = setTimeout(() => ws.readyState === WebSocket.CONNECTING && drop(), CONNECT_MS);
        ws.addEventListener("open", () => {
            opened = true;
            if (link.stop.signal.aborted) return ws.close();
            if (link.size) send(link, OP_RESIZE, link.size);
            onOpen?.();
        });
        ws.addEventListener("message", ({ data }: MessageEvent<ArrayBuffer | string>) => {
            if (link.ws !== ws || typeof data === "string" || data.byteLength === 0) return;
            link.heard?.();
            const bytes = new Uint8Array(data);
            received(link, bytes[0]!, bytes.subarray(1));
        });
        ws.addEventListener("close", ({ code, reason }) => end(code, reason));
        link.stop.signal.addEventListener("abort", () => end(1000));
    });
}

function received(link: Link, op: number, payload: Uint8Array): void {
    const { termID } = link;
    const say = (what: string, ...args: unknown[]) => emitEvent(`terminal:${what}:${termID}`, ...args);
    const text = () => new TextDecoder().decode(payload);
    switch (op) {
        case OP_INPUT:
            return say("output", uint8ToBase64(payload));
        case OP_SCREEN:
            // From now on all is as if the connection had never been gone.
            link.away = false;
            say("back");
            return say("output", uint8ToBase64(payload));
        case OP_SHELL:
            link.take = false;
            return say("shell", text());
        case OP_RECORDING:
            return say("recording", text());
        case OP_SHARE:
            link.id = (JSON.parse(text()) as { id: string }).id;
            if (link.ending) return endNow(link);
            return say("share", link.id);
        case OP_HOST_USER:
            return say("hostUser", text());
        case OP_TRANSFER:
            return say("transfer", JSON.parse(text()), transferOf(link));
        case OP_FILE_DATA:
            return say("transfer", payload, transferOf(link));
    }
}

// Bytes are file data, anything else a message about the transfer.
const transferOf = (link: Link): SendTransfer => (message) =>
    message instanceof Uint8Array ? send(link, OP_FILE_DATA, message) : send(link, OP_TRANSFER, JSON.stringify(message));

/** What a dead connection cannot take is lost, as on any line that is cut. */
function send(link: Link, op: number, payload: string | ArrayLike<number>): void {
    if (link.ws?.readyState !== WebSocket.OPEN) return;
    const bytes = typeof payload === "string" ? new TextEncoder().encode(payload) : payload;
    const frame = new Uint8Array(1 + bytes.length);
    frame[0] = op;
    frame.set(bytes, 1);
    link.ws.send(frame);
}

/** A phone cuts the connections of a page in the background and does not tell it: when the
 *  page is there again, the server has to answer at once. */
function watch(link: Link): () => void {
    let timer: ReturnType<typeof setTimeout> | undefined;
    const ask = () => {
        const ws = link.ws;
        if (document.visibilityState === "hidden" || ws?.readyState !== WebSocket.OPEN || !link.size || timer) return;
        const settled = () => {
            clearTimeout(timer);
            timer = link.heard = undefined;
        };
        link.heard = settled;
        timer = setTimeout(() => {
            settled();
            if (link.ws !== ws) return;
            // Its close would only be noticed after minutes.
            ws.dispatchEvent(new CloseEvent("close", { code: 1006 }));
            ws.close();
        }, ANSWER_MS);
        send(link, OP_ALIVE, "");
    };
    const events: [EventTarget, string][] = [[document, "visibilitychange"], [window, "online"], [window, "pageshow"]];
    for (const [target, name] of events) target.addEventListener(name, ask);
    return () => {
        clearTimeout(timer);
        for (const [target, name] of events) target.removeEventListener(name, ask);
    };
}

/** Why no terminal opened. A browser does not say: the same request without a WebSocket does. */
async function whyNotOpened(path: string): Promise<unknown> {
    const unknown = () => new Error(foreignPage(getSession()?.serverURL ?? "") ?? t("common:error.noTerminal"));
    try {
        await authFetch(path);
    } catch (e) {
        if (e instanceof ApiError && e.status !== 400) return e;
    }
    return unknown();
}

/** Why there is no way back to a terminal, or nothing if another try may help. */
async function whyGone(link: Link): Promise<string | undefined> {
    try {
        await authFetch(attachPath(link), { signal: link.stop.signal });
    } catch (e) {
        if (e instanceof Error && e.name === "SessionExpiredError") return ACCESS_ENDED;
        if (!(e instanceof ApiError)) return undefined;
        if (e.status === 404) return CONNECTION_LOST;
        if (e.status === 403) return ACCESS_ENDED;
    }
    return undefined;
}

export async function SendTerminalInput(termID: string, data: number[]): Promise<void> {
    const link = links.get(termID);
    if (link) send(link, OP_INPUT, data);
}

export async function ResizeTerminal(termID: string, cols: number, rows: number): Promise<void> {
    const link = links.get(termID);
    if (!link) return;
    link.size = JSON.stringify({ Columns: cols, Rows: rows });
    send(link, OP_RESIZE, link.size);
}

/** Goes on here with a terminal that another page has. */
export function TakeTerminal(termID: string): void {
    const link = links.get(termID);
    if (!link) return;
    link.take = true;
    link.goOn?.();
}

/** This page is done with the terminal, which goes on. One that nobody can know of yet ends. */
export async function LeaveTerminal(termID: string): Promise<void> {
    const link = links.get(termID);
    if (!link) return;
    if (!link.id && link.size && link.ws) {
        link.ending = true;
        return;
    }
    leave(link);
}

function leave(link: Link): void {
    links.delete(link.termID);
    const { ws } = link;
    link.stop.abort(new Error("closed")); // i18n-ignore: nobody reads it
    if (ws?.readyState === WebSocket.OPEN) ws.close();
}

function endNow(link: Link): void {
    leave(link);
    closeTerminal(link.projectID, link.id).catch(() => {}); // it is in the list of open ones then
}

// Utility: base64-encode a Uint8Array (Terminal.tsx decodes via atob).
function uint8ToBase64(bytes: Uint8Array): string {
    let binary = "";
    for (const byte of bytes) binary += String.fromCharCode(byte);
    return btoa(binary);
}
