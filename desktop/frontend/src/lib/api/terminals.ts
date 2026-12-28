import { ApiError } from "../apiError";
import { authFetch, authJSON } from "../auth";
import type * as api from "./schema.gen";

/** A terminal of the user that runs, here or left on another device (docs/design/terminal-stays.md). */
export type KeptTerminal = api.KeptTerminal;

export const listTerminals = async (): Promise<KeptTerminal[]> => (await authJSON<api.KeptTerminals>("/api/v1/terminals")).terminals;

/** Ends one, on whatever device it is open. */
export async function closeTerminal(projectID: string, id: string): Promise<void> {
    try {
        // Also when the page is left right after.
        await authFetch(`/api/v1/projects/${encodeURIComponent(projectID)}/terminals/${encodeURIComponent(id)}`, { method: "DELETE", keepalive: true });
    } catch (e) {
        if (!(e instanceof ApiError && e.status === 404)) throw e; // it has ended since
    }
}
