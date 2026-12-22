import { useCallback, useEffect, useRef, useState } from "react";

import { EventsOff, EventsOn } from "@wails/runtime/runtime";
import { UploadFile } from "@wails/go/app/App";
import { UploadBrowserFile } from "@/platform/App.web";
import { joinPath } from "./paths";

// UploadProgress is a lightweight event the browser UI can subscribe to
// so we render a toast or overlay while dropped files are transferring.
export interface UploadProgress {
    filename: string;
    done: number;
    total: number;
    error?: string;
}

// Desktop path: Wails' OS-drop bridge emits "files:os-drop" with
// { paths: string[] }. We translate each absolute path into an
// UploadFile call targeting the currently-browsed remote directory.
// Web path: the browser lets us register HTML5 dragover/drop on any
// element. The returned helpers wire those for us.

interface UseDragDropOpts {
    projectID: string;
    sessionHash: string;
    currentPath: string;
    /** Whether the caller may write files; if not, a drop does nothing. */
    enabled: boolean;
    /** Fires once at the start of every non-empty drop sequence,
     *  before the first UploadFile / UploadBrowserFile call. The
     *  Files toolbar wires this to setTransfersDrawerOpen(true) so
     *  the drawer auto-opens for drag-drop the same way it already
     *  does for the Upload button. Skipped on empty drops so the
     *  drawer doesn't pop on a no-op gesture. */
    onStart?: () => void;
    onFinished?: () => void;
    onError?: (err: string) => void;
    onProgress?: (p: UploadProgress) => void;
}

export function useDragDrop({
    projectID,
    sessionHash,
    currentPath,
    enabled,
    onStart,
    onFinished,
    onError,
    onProgress,
}: UseDragDropOpts) {
    const [dragOver, setDragOver] = useState(false);
    // Keep the latest path in a ref so the event listeners (registered
    // once) always upload into the directory the user is *currently*
    // viewing, not whatever path was live when the subscription opened.
    //
    // In an effect rather than during render: the listeners read it
    // from a drop callback, which is well after commit, and a mutation
    // during a render React later discards would leave it wrong.
    const pathRef = useRef(currentPath);
    useEffect(() => {
        pathRef.current = currentPath;
    }, [currentPath]);

    // Sends what was dropped, one after another, up to the first error.
    // send gets the target path; false means that the user kept the file
    // that was there.
    const sendAll = useCallback(
        async <T,>(items: T[], nameOf: (item: T) => string, send: (target: string, item: T) => Promise<boolean | void>) => {
            if (items.length === 0) return;
            // The user may open another folder while these are sent.
            const dir = pathRef.current;
            const total = items.length;
            onStart?.();
            let sent = 0;
            for (const [done, item] of items.entries()) {
                const filename = nameOf(item);
                onProgress?.({ filename, done, total });
                try {
                    if ((await send(joinPath(dir, filename), item)) !== false) sent++;
                } catch (err) {
                    const error = String(err instanceof Error ? err.message : err);
                    onError?.(`upload ${filename}: ${error}`);
                    onProgress?.({ filename, done, total, error });
                    return;
                }
            }
            onProgress?.({ filename: "", done: total, total });
            if (sent > 0) onFinished?.();
        },
        [onStart, onFinished, onError, onProgress],
    );

    // --- Desktop: Wails OS drop --------------------------------------
    useEffect(() => {
        if (!enabled) return;
        EventsOn("files:os-drop", (payload: { paths?: string[] }) =>
            sendAll(payload?.paths || [], basenameOSPath, (target, p) => UploadFile(projectID, sessionHash, target, p)),
        );
        return () => {
            EventsOff("files:os-drop");
        };
    }, [enabled, projectID, sessionHash, sendAll]);

    // --- Web: HTML5 drop handlers — returned so a container element
    // can spread them on.
    const dropHandlers = {
        onDragOver: (e: React.DragEvent) => {
            if (e.dataTransfer?.types?.includes("Files")) {
                // Also when refused, or the browser would open the file.
                e.preventDefault();
                if (enabled) setDragOver(true);
                else e.dataTransfer.dropEffect = "none";
            }
        },
        onDragLeave: (e: React.DragEvent) => {
            if (e.currentTarget === e.target) setDragOver(false);
        },
        onDrop: async (e: React.DragEvent) => {
            e.preventDefault();
            setDragOver(false);
            if (!enabled) return;
            const files = Array.from(e.dataTransfer?.files || []);
            await sendAll(files, (f) => f.name, (target, f) => UploadBrowserFile(projectID, sessionHash, target, f));
        },
    };

    return { dragOver, dropHandlers };
}

// basenameOSPath tolerates either / or \ separators — Wails on Windows
// hands us backslash paths from File Explorer.
function basenameOSPath(p: string): string {
    const i = Math.max(p.lastIndexOf("/"), p.lastIndexOf("\\"));
    return i >= 0 ? p.slice(i + 1) : p;
}
