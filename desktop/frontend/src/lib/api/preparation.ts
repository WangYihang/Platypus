import { authFetch, authJSON } from "../auth";
import type * as api from "./schema.gen";

// How far a host is that gets its plugins (docs/design/host-preparing.md).

export type Preparation = api.HostPreparationView;
export type PreparationRound = api.PreparationRound;
export type PreparationMilestone = api.PreparationMilestone;
export type PreparedPlugin = api.PreparedPluginView;
export type PreparedHost = api.PreparedHost;

const of = (pid: string, hid: string) => `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/preparation`;

/** The rounds of a host. Of plugins only what changed after `after`. */
export const getPreparation = (pid: string, hid: string, after = 0) => authJSON<Preparation>(`${of(pid, hid)}?after=${after}`);

/** The hosts of a project that have a round, the newest first. */
export const listPreparations = async (pid: string) =>
    (await authJSON<api.PreparedHosts>(`/api/v1/projects/${encodeURIComponent(pid)}/preparations`)).hosts;

/** Installs what the host lacks. The server does it after it has answered. */
export async function retryPreparation(pid: string, hid: string): Promise<void> {
    await authFetch(`${of(pid, hid)}/retry`, { method: "POST" });
}
