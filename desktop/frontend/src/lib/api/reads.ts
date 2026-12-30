// Reading something from a host now. The server answers with the result, or after
// 2 seconds that it goes on, or waits until the server is less busy; the inventory status says when it is done.
import { t } from "@/i18n";

import { authJSON } from "../auth";
import { readStatus } from "../readStatus";
import { getInventoryStatus, type HostEnvResponse } from "./hosts";
import type * as api from "./schema.gen";

export type StillReading = api.StillReading;

/** A kind of inventory, or what only a person starts. */
export type ReadName = api.InventoryKindStatus["kind"] | api.ReadStatus["read"];

const LOOK_EVERY_MS = 2000;

/** Waits until it is read. Throws why, if it could not be. */
export async function readEnded(pid: string, hid: string, { read, reading_since_unix, waiting_task_id }: StillReading): Promise<void> {
    let waits = !!waiting_task_id;
    for (;;) {
        await new Promise((r) => setTimeout(r, LOOK_EVERY_MS));
        const st = readStatus(await getInventoryStatus(pid, hid), read);
        if (st?.reading_since_unix) {
            waits = !!st.waiting_task_id;
            continue;
        }
        if (waits && st && st.last_attempt_unix < reading_since_unix) throw new Error(t("common:error.readNotStarted"));
        // The host went away, or the server was started again.
        if (!st || st.last_attempt_unix < reading_since_unix) throw new Error(t("common:error.readNotEnded"));
        if (st.last_error) throw new Error(st.last_error);
        return;
    }
}

/** Has the host read by `path`. Undefined: it took longer, and is stored now. */
export async function readNow<T>(pid: string, hid: string, path: string): Promise<T | undefined> {
    const answer = await authJSON<T | { reading: StillReading }>(`/api/v1/projects/${pid}/hosts/${hid}/${path}`, { method: "POST" });
    if (!answer || typeof answer !== "object" || !("reading" in answer)) return answer as T;
    await readEnded(pid, hid, answer.reading);
    return undefined;
}

export const refreshHostEnvironment = (pid: string, hid: string) => readNow<HostEnvResponse>(pid, hid, "env/refresh");

export const refreshHostCommandHistory = (pid: string, hid: string) => readNow<api.RefreshHistoryResult>(pid, hid, "command-history/refresh");
