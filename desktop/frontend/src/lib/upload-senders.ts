// upload-senders.ts: what this page is sending now, for the transfer lists
// to show and to control. The server only sees an upload without new parts;
// whether that is a pause, a lost connection or a closed page is known here.

import { ApiError } from "./apiError";
import { wait } from "./retryWait";

/** What a transfer waits for after an error. */
export const waitsFor = (e: unknown): SenderState => (e instanceof ApiError && e.code === "offline" ? "no-host" : "no-connection");

/** comparing: a file chosen to go on with is compared with what was sent. */
export type SenderState = "sending" | "pausing" | "paused" | "no-connection" | "no-host" | "comparing";

export class Sender {
    private pauseAsked = false;
    private at: SenderState = "sending";
    private wake = () => {};

    get state(): SenderState {
        if (!this.pauseAsked) return this.at;
        return this.at === "sending" ? "pausing" : "paused";
    }

    /** Whether the user wants no further part sent. */
    get stopped(): boolean {
        return this.pauseAsked;
    }

    show(state: SenderState) {
        if (this.at === state) return;
        this.at = state;
        changed();
    }

    /** Stops after the part under way. */
    pause() {
        this.pauseAsked = true;
        changed();
    }

    /** Ends a pause, or a wait. */
    resume() {
        this.pauseAsked = false;
        this.wake();
        changed();
    }

    async sleep(ms: number, signal?: AbortSignal): Promise<void> {
        await Promise.race([wait(ms, signal), new Promise<void>((resolve) => (this.wake = resolve))]);
    }
}

const senders = new Map<string, Sender>();
const listeners = new Set<() => void>();
let running = 0;
let version = 0;

function changed() {
    version++;
    for (const fn of listeners) fn();
}

export function onSendersChange(fn: () => void): () => void {
    listeners.add(fn);
    return () => listeners.delete(fn);
}

/** Another number after every change. */
export const sendersVersion = () => version;

const downloads = new Map<string, Sender>();

/** Shows a download of this page as its own state, whatever the server says of it, until it is over. */
export function startDownload(transferId: string): Sender {
    const s = new Sender();
    downloads.set(transferId, s);
    changed();
    return s;
}

export function endDownload(transferId: string) {
    if (downloads.delete(transferId)) changed();
}

export const downloadOf = (transferId: string): Sender | undefined => downloads.get(transferId);

export const senderOf = (transferId: string): Sender | undefined => senders.get(transferId);

/** Whether leaving the page would stop an upload, of any size. */
export const isUploading = () => running > 0;

/** Whether an upload in parts is among them. */
export const isSending = () => senders.size > 0;

/** Counts an upload of this page until it has ended. */
export async function whileUploading<T>(work: () => Promise<T>): Promise<T> {
    running++;
    changed();
    try {
        return await work();
    } finally {
        running--;
        changed();
    }
}

/** Runs work as the sender of an upload in parts. */
export async function asSender<T>(transferId: string, work: (s: Sender) => Promise<T>): Promise<T> {
    const s = new Sender();
    senders.set(transferId, s);
    remember(transferId);
    changed();
    try {
        return await work(s);
    } finally {
        senders.delete(transferId);
        changed();
    }
}

// The uploads this tab has sent, which outlive a reload of the page: after
// one it is certain that nobody sends them.
const SENT_KEY = "platypus.uploads.sent";

function sentHere(): string[] {
    try {
        return JSON.parse(sessionStorage.getItem(SENT_KEY) ?? "[]") as string[];
    } catch {
        return [];
    }
}

function remember(id: string) {
    try {
        sessionStorage.setItem(SENT_KEY, JSON.stringify([...new Set([...sentHere(), id])]));
    } catch {
        // No storage: the lists then wait for a minute without parts.
    }
}

export const wasSentHere = (transferId: string) => sentHere().includes(transferId);
