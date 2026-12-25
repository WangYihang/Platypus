// uploadPhase.ts: where an upload is (docs/design/resumable-upload.md, "One
// entry, and the UI"). Apart from what sends one, which the status bar that
// counts them does not need.

import type { TransferItem } from "./transfers";
import { type SenderState, downloadOf, senderOf, wasSentHere } from "./upload-senders";

/**
 * Where an upload is. From "left" on nobody sends it: it waits for its
 * file, for nothing but the finish, or for another user.
 */
export type UploadPhase = SenderState | "finishing" | "target-changed" | "left" | "left-complete" | "left-by-other";

// No part for so long: no page is sending.
const LEFT_MS = 60_000;

/** The row as this page knows it: the server calls a download over that this page goes on with. */
export function asKnownHere(it: TransferItem): TransferItem {
    const over = it.status === "failed" || (it.status === "canceled" && it.error_message !== "canceled");
    return over && downloadOf(it.id) ? { ...it, status: "running", error_message: undefined, finished_at: undefined } : it;
}

/** Undefined for a transfer that only moves, has ended, or is of another
 *  page and no upload in parts. */
export function uploadPhase(it: TransferItem, userId: string | undefined, now: Date): UploadPhase | undefined {
    const download = it.status === "running" ? downloadOf(it.id) : undefined;
    if (download) return download.state === "sending" ? undefined : download.state;
    const u = it.upload;
    if (it.status !== "running" || !u) return undefined;
    if (u.state === "finishing") return "finishing";
    if (u.state === "target_changed") return "target-changed";
    const sender = senderOf(it.id);
    if (sender) return sender.state;
    if (!wasSentHere(it.id) && now.getTime() - Date.parse(u.last_active_at) < LEFT_MS) return undefined;
    if (it.user_id !== userId) return "left-by-other";
    return u.received < it.total_bytes ? "left" : "left-complete";
}

/** Whether nothing happens until somebody does something. */
export const isLeft = (phase: UploadPhase | undefined) =>
    phase === "left" || phase === "left-complete" || phase === "left-by-other";
