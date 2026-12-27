import { toast } from "sonner";

import { type BulkTask, postJSON, taskOfOneEnded } from "@/lib/api/bulk";
import { humanizeError } from "@/lib/humanizeError";
import { DeleteFile, type FileEntryDTO, Mkdir, RenameFile } from "@/platform/App.web";
import { t } from "@/i18n";

interface Removal {
    projectID: string;
    agentID: string;
    paths: string[];
    /** The entry of the first path. */
    first: FileEntryDTO;
    /** The trash of the host, and where the first goes in it; false deletes for good. */
    trash: false | { root: string; to: string };
    onEnd: () => void;
}

/** Deletes entries of a folder, or moves them to the trash, and says what became
 *  of them. Many, or a whole folder, take time: the server goes on with them alone. */
export async function removeEntries(what: Removal): Promise<void> {
    const { paths, first, trash } = what;
    if (paths.length > 1 || (first.isDir && !trash)) await start(what).catch((err) => toast.error(humanizeError(err)));
    else await removeOne(what);
}

async function removeOne({ projectID, agentID, paths: [path = ""], first: { name }, trash, onEnd }: Removal) {
    try {
        if (trash) {
            // It may be there; the rename says of a real problem.
            await Mkdir(projectID, agentID, trash.root, true, 0o700).catch(() => {});
            await RenameFile(projectID, agentID, path, trash.to);
        } else {
            await DeleteFile(projectID, agentID, path, false);
        }
        toast.success(t(trash ? "files:done.trashed" : "files:done.deleted", { count: 1 }));
    } catch (error) {
        toast.error(t(trash ? "files:failed.trash" : "files:failed.delete", { name, error: humanizeError(error) }));
    }
    onEnd();
}

/** Returns when the server has begun. */
async function start({ projectID, agentID, paths, trash, onEnd }: Removal) {
    const count = paths.length;
    const base = `/api/v1/projects/${encodeURIComponent(projectID)}/agents/${encodeURIComponent(agentID)}/fs`;
    const { id } = await postJSON<BulkTask>(`${base}/${trash ? "trash" : "delete"}`, trash ? { paths } : { paths, recursive: true });
    // The status bar shows that it runs.
    toast.info(t(trash ? "files:removing.trashing" : "files:removing.deleting", { count }), { id });
    void taskOfOneEnded(projectID, id)
        .then(({ state, removed }) => {
            if (state === "succeeded") return void toast.success(t(trash ? "files:done.trashed" : "files:done.deleted", { count }), { id });
            toast.error(t(trash ? "files:failed.someTrashed" : "files:failed.someDeleted", { done: removed?.done ?? 0, total: count }), { id });
        })
        .catch((err) => toast.error(humanizeError(err), { id }))
        .finally(onEnd);
}
