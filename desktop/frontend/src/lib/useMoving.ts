import { useMemo, useSyncExternalStore } from "react";

import { getSession } from "./auth";
import { TERMINAL_STATUSES, type TransferItem } from "./transfers";
import { onSendersChange, sendersVersion } from "./upload-senders";
import { asKnownHere, isLeft, uploadPhase } from "./uploadPhase";
import { useNow } from "./useNow";

/** Renders again when this page starts, pauses or ends an upload. */
export const useSenders = () => useSyncExternalStore(onSendersChange, sendersVersion);

export const userId = () => getSession()?.user.id;

/** The rows, with what this page knows of its own downloads. */
export function useKnownHere<R extends TransferItem[] | null>(rows: R): R {
    const version = useSenders();
    // oxlint-disable-next-line react/exhaustive-deps -- version stands for what asKnownHere reads
    return useMemo(() => rows && (rows.map(asKnownHere) as R), [rows, version]);
}

/** The transfers that move by themselves, not those that wait for a user. */
export function useMoving(rows: TransferItem[]): TransferItem[] {
    useSenders();
    const active = rows.filter((it) => !TERMINAL_STATUSES.has(it.status));
    const now = useNow(active.some((it) => it.upload));
    return active.filter((it) => {
        const phase = uploadPhase(it, userId(), now);
        return !isLeft(phase) && phase !== "paused";
    });
}
