import { useEffect, useMemo } from "react";
import { useQuery } from "@tanstack/react-query";

import { ReadFile } from "@/platform/App.web";
import { fsReadPreviewURL } from "@/lib/fs-preview";
import { NOT_OF_PAGE } from "@/lib/refreshPage";

// Reading a file of a host, for all viewers. A malformed answer is an error, not an empty
// view.

// bytesFromWailsRead checks what ReadFile hands back.
export function bytesFromWailsRead(raw: unknown): Uint8Array {
    if (raw instanceof Uint8Array) return raw;
    if (Array.isArray(raw)) return new Uint8Array(raw as number[]);
    throw new Error(`unexpected ReadFile shape: ${typeof raw}`);
}

// decodeText reads bytes as UTF-8, falling back to Latin-1 for files
// with invalid UTF-8 sequences so a script with a stray byte still
// opens instead of erroring.
export function decodeText(bytes: Uint8Array): string {
    try {
        return new TextDecoder("utf-8", { fatal: true }).decode(bytes);
    } catch {
        return new TextDecoder("latin1").decode(bytes);
    }
}

export interface RemoteFileArgs {
    projectID: string;
    sessionHash: string;
    path: string;
    /** Skip the read entirely — e.g. the file is over an inline size cap. */
    enabled?: boolean;
}

export function remoteFileKey(a: RemoteFileArgs) {
    return ["remoteFile", a.projectID, a.sessionHash, a.path] as const;
}

/** Whole-file read, normalised to bytes. */
export function useRemoteFileBytes(args: RemoteFileArgs) {
    const { projectID, sessionHash, path, enabled = true } = args;
    return useQuery({
        queryKey: remoteFileKey({ projectID, sessionHash, path }),
        queryFn: async () => bytesFromWailsRead(await ReadFile(projectID, sessionHash, path, 0, 0)),
        enabled,
        // File contents are fetched to be displayed once. Re-reading on
        // window focus would re-download the whole thing behind a
        // viewer the operator is already looking at.
        refetchOnWindowFocus: false,
        // The open file: loading it again would drop edits and playback.
        meta: NOT_OF_PAGE,
        retry: false,
    });
}

/** Whole-file read, decoded as text. */
export function useRemoteFileText(args: RemoteFileArgs) {
    const q = useRemoteFileBytes(args);
    const text = useMemo(() => (q.data ? decodeText(q.data) : null), [q.data]);
    return { ...q, text };
}

export interface RemoteObjectURLArgs extends RemoteFileArgs {
    /** Blob type. Falls back to the browser's sniffing when empty. */
    mime?: string;
}

/** A whole file as an object URL, revoked when it changes or the caller unmounts. */
export function useRemoteObjectURL(args: RemoteObjectURLArgs) {
    const { mime, ...fileArgs } = args;
    const q = useRemoteFileBytes(fileArgs);

    const url = useMemo(() => {
        if (!q.data) return null;
        return URL.createObjectURL(new Blob([q.data as BlobPart], { type: mime || undefined }));
    }, [q.data, mime]);

    useEffect(() => {
        if (!url) return;
        return () => URL.revokeObjectURL(url);
    }, [url]);

    return { ...q, url };
}

/**
 * A signed URL, valid for a short time, that the browser loads the file
 * from itself: in parts as it needs them, with no bytes through React.
 */
export function useRemotePreviewURL({ projectID, sessionHash, path, enabled = true }: RemoteFileArgs) {
    const q = useQuery({
        queryKey: [...remoteFileKey({ projectID, sessionHash, path }), "url"],
        queryFn: () => fsReadPreviewURL(projectID, sessionHash, path),
        enabled,
        refetchOnWindowFocus: false,
        // The open file: loading it again would drop edits and playback.
        meta: NOT_OF_PAGE,
        retry: false,
    });
    return { ...q, url: q.data ?? null };
}

export interface RemoteFileRangeArgs extends RemoteFileArgs {
    /** Byte offset to start at. */
    offset: number;
    /** How many bytes to ask for. */
    length: number;
}

/**
 * A part of a file as text. The offset is in the key, so pages that were read come from the
 * cache.
 */
export function useRemoteFileRangeText(args: RemoteFileRangeArgs) {
    const { projectID, sessionHash, path, offset, length, enabled = true } = args;
    const q = useQuery({
        queryKey: [...remoteFileKey({ projectID, sessionHash, path }), "range", offset, length],
        queryFn: async () =>
            bytesFromWailsRead(await ReadFile(projectID, sessionHash, path, offset, length)),
        enabled,
        refetchOnWindowFocus: false,
        // The open file: loading it again would drop edits and playback.
        meta: NOT_OF_PAGE,
        retry: false,
        // Keep the previous page on screen while the next one loads,
        // instead of flashing empty between pages.
        placeholderData: (prev) => prev,
    });
    const text = useMemo(() => (q.data ? decodeText(q.data) : null), [q.data]);
    return { ...q, text };
}
