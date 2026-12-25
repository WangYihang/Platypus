import { useEffect, useRef, useState } from "react";

import { ApiError } from "@/lib/apiError";
import { authFetch } from "@/lib/auth";
import { fsPath } from "@/lib/upload-parts";

/** Whether the folder is on the host; undefined if that cannot be found out,
 *  such as without the permission files:read. */
async function folderExists(projectId: string, agentId: string, folder: string, signal: AbortSignal): Promise<boolean | undefined> {
    try {
        await authFetch(`${fsPath({ projectId, agentId }, "stat")}?path=${encodeURIComponent(folder)}`, { signal });
        return true;
    } catch (e) {
        return e instanceof ApiError && e.code === "not_found" ? false : undefined;
    }
}

/** A folder that is looked at before files go there: the upload makes one that is
 *  not on the host, so a typing mistake would go unnoticed. */
export function useCheckedFolder(projectId: string, agentId: string, start: string) {
    const [folder, setFolder] = useState(start);
    // Why somebody has to look at it again: it is new, or nobody knows.
    const [doubt, setDoubt] = useState<"new" | "unknown">();
    const [checking, setChecking] = useState(false);
    const asked = useRef<AbortController>(undefined);
    useEffect(() => () => asked.current?.abort(), []);
    return {
        folder,
        doubt,
        checking,
        type: (text: string) => {
            setFolder(text);
            setDoubt(undefined);
        },
        /** Calls go at once if the folder exists or its doubt was shown, else shows the doubt. */
        check: async (go: (folder: string) => void) => {
            const path = folder.trim();
            if (doubt) return go(path);
            const { signal } = (asked.current = new AbortController());
            setChecking(true);
            const exists = await folderExists(projectId, agentId, path, signal);
            if (signal.aborted) return;
            setChecking(false);
            if (exists) go(path);
            else setDoubt(exists === false ? "new" : "unknown");
        },
    };
}
