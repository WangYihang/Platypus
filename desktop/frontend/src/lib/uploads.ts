// uploads.ts: what a row of the transfer lists offers for an upload
// (docs/design/resumable-upload.md, "One entry, and the UI").

import { getHost } from "./api/hosts";
import { nth } from "./list";
import { cancelTransfer, type TransferItem } from "./transfers";
import { continueUpload } from "./upload-parts";
import { uploadFile } from "./file-upload";
import { endDownload, senderOf, whileUploading } from "./upload-senders";
import { askReplace } from "./uploadQuestions";
import { getActiveServerId } from "./servers";
import { t } from "@/i18n";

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
    // One that was dropped keeps the user of the host.
    return uploadFile({ ...(await contextOf(it)), file, again: it.origin && it.id });
}

/** Cancels any transfer. A paused upload of this page learns it at once. */
export async function cancel(it: TransferItem): Promise<void> {
    await cancelTransfer({ projectId: it.project_id, transferId: it.id });
    senderOf(it.id)?.resume();
    endDownload(it.id);
}
