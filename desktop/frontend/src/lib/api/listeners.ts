import { WAIT } from "../answer";
import { authJSON } from "../auth";
import type * as api from "./schema.gen";

// What a host listens on now, and the processes behind it (#447). Read from
// the agent, not stored.

export type Exposure = api.InventoryListener["exposure"];

export type ListenerOwner = api.ListenerOwner;

export type Listener = api.InventoryListener;

export type HostListeners = api.HostListeners;

export const listHostListeners = (pid: string, hid: string) =>
    authJSON<HostListeners>(`/api/v1/projects/${pid}/hosts/${hid}/listeners`, { waitMs: WAIT.host });
