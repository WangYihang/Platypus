// uploads.ts: what a row of the transfer lists says and offers about an
// upload (docs/design/resumable-upload.md, "One entry, and the UI").

import { getHost } from "./api/hosts";
import { nth } from "./list";
import { cancelTransfer, type TransferItem } from "./transfers";
import { continueUpload } from "./upload-parts";
import { uploadFile } from "./file-upload";
import { type SenderState, senderOf, wasSentHere, whileUploading } from "./upload-senders";
import { askReplace } from "./uploadQuestions";
import { getActiveServerId } from "./servers";
import { t } from "@/i18n";

/**
 * Where an upload is. From "left" on nobody sends it: it waits for its
 * file, for nothing but the finish, or for another user.
 */
export type UploadPhase = SenderState | "finishing" | "target-changed" | "left" | "left-complete" | "left-by-other";

// No part for so long: no page is sending.
const LEFT_MS = 60_000;

/** Undefined for all that is no upload in parts, has ended, or is sent by
 *  another page. */
export function uploadPhase(it: TransferItem, userId: string | undefined, now: Date): UploadPhase | undefined {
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

/** Whether it can be sent again from the start: a file by its full path. */
export const canStartAgain = (it: TransferItem, userId: string | undefined) =>
    it.direction === "upload" &&
    (it.status === "failed" || it.status === "canceled") &&
    it.user_id === userId &&
    /^(\/|[A-Za-z]:)/.test(it.paths[0] ?? "");

async function contextOf(it: TransferItem) {
    const serverId = getActiveServerId();
    if (!serverId) throw new Error(t("common:error.notLoggedIn"));
    const { agent_id } = await getHost(it.project_id, it.host_id);
    if (!agent_id) throw new Error(t("transfers:error.noAgent"));
    return { serverId, projectId: it.project_id, agentId: agent_id, path: nth(it.paths, 0), confirmReplace: askReplace };
}

/** Goes on with an upload that was left; without its file if all of it was
 *  sent. Resolves with whether the file is on the host. */
export const continueLeft = (it: TransferItem, file?: File) =>
    whileUploading(async () => continueUpload({ ...(await contextOf(it)), file }, it.id));

export async function startAgain(it: TransferItem, file: File): Promise<boolean> {
    return uploadFile({ ...(await contextOf(it)), file });
}

/** Cancels any transfer. A paused upload of this page learns it at once. */
export async function cancel(it: TransferItem): Promise<void> {
    await cancelTransfer({ projectId: it.project_id, transferId: it.id });
    senderOf(it.id)?.resume();
}
