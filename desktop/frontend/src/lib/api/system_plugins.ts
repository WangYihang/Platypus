// The system plugins that the server has, signed by the system publisher and not from the
// marketplace. Every signed-in user may list them. Empty when the server has none; the
// wizard then says so.

import { authJSON } from "../auth";
import type * as api from "./schema.gen";

export type SystemPlugin = api.SystemPluginInfo;

/**
 * listSystemPlugins fetches the server's system-plugin catalog.
 * Empty array on a fresh deployment that hasn't run the publisher;
 * caller should render an empty-state hint in that case.
 */
export async function listSystemPlugins(): Promise<SystemPlugin[]> {
    const r = await authJSON<api.SystemPluginsResponse>("/api/v1/system-plugins");
    return r.plugins ?? [];
}
