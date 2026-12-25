import { authFetch, authJSON } from "../auth";
import type * as api from "./schema.gen";

/** Something a person or a task does on a host now (#656). */
export type HostWorkItem = api.HostWorkItem;
export type HostWorkList = api.HostWorkList;

/** What is done on one host or on all of a project, the longest first. */
export async function listHostWork(projectID: string, hostID?: string): Promise<HostWorkList> {
    return authJSON<HostWorkList>(`/api/v1/projects/${projectID}/host_work${hostID ? `?host_id=${hostID}` : ""}`);
}

/** Ends the terminal of somebody else, who reads who did it. */
export async function endTerminal(projectID: string, id: string): Promise<void> {
    await authFetch(`/api/v1/projects/${projectID}/shared/${encodeURIComponent(id)}`, { method: "DELETE" });
}
