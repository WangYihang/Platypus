import { useEffect, useMemo, useRef } from "react";
import { type InfiniteData, useQueryClient } from "@tanstack/react-query";

import type { Page } from "@/lib/api";
import { NotifyEvent, onConnectionStateChange, onNotify } from "@/lib/notify";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { type TransferItem, type TransferQuery, listTransfers } from "@/lib/transfers";

type Pages = InfiniteData<Page<TransferItem>>;

/**
 * useTransferPages is the project's transfers, page by page, kept current
 * by the update events. Bytes are written into the rows on screen. A new
 * transfer, or a new status, may belong elsewhere in a filtered list, so
 * the server is asked again.
 */
export function useTransferPages(projectID: string, query: TransferQuery) {
    const client = useQueryClient();
    const key = useMemo(() => qk.transfers(projectID, query), [projectID, query]);
    const seen = useRef(new Map<string, string>());
    useEffect(
        () =>
            onNotify(NotifyEvent.FileTransferUpdated, (data: unknown) => {
                const it = data as TransferItem;
                if (it?.project_id !== projectID) return;
                const patch = (row: TransferItem) => {
                    if (row.id !== it.id) return row;
                    if (!seen.current.has(it.id)) seen.current.set(it.id, row.status);
                    return { ...row, ...it };
                };
                client.setQueryData<Pages>(
                    key,
                    (old) => old && { ...old, pages: old.pages.map((p) => ({ ...p, items: p.items.map(patch) })) },
                );
                if (seen.current.get(it.id) === it.status) return;
                seen.current.set(it.id, it.status);
                void client.invalidateQueries({ queryKey: key });
            }),
        [client, key, projectID],
    );
    // What happened while the events were cut off.
    useEffect(
        () =>
            onConnectionStateChange((_, state) => {
                if (state === "connected") void client.invalidateQueries({ queryKey: key });
            }),
        [client, key],
    );
    return usePagedList(key, (cursor) => listTransfers(projectID, query, cursor), { keepPrevious: true });
}
