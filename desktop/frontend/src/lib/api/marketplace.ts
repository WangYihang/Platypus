// Frontend client for the marketplace catalog endpoints.
// Mirrors the server-side shape in internal/core/plugin/queries.go's
// PluginRow + RefreshStatus. The catalog itself is a SQLite-cached
// mirror of the platypus-plugins index repo; the UI never talks to
// the index directly.

import { WAIT } from "../answer";
import { authJSON } from "../auth";
import { updateSetting } from "./settings";
import type * as api from "./schema.gen";

/**
 * One plugin version cached from the index. Capabilities are the
 * declared (request) set — what the plugin asks for. The
 * operator-confirmed (granted) set is decided at install time.
 */
export type MarketplacePlugin = api.PluginRow;

export interface MarketplaceRefreshStatus {
    index_url: string;
    last_fetched_unix: number;
    last_status: "ok" | "http_error" | "parse_error" | "fetch_error" | "db_error" | "signature_error" | "older_index" | "not_published";
    last_error?: string;
    plugin_count: number;
    /** When the signed index was made; absent when it is not signed. */
    signed_at_unix?: number;
}

export interface MarketplaceStatus {
    /** False: the server has no index to sync from. */
    configured: boolean;
    /** The index is the official directory. */
    official: boolean;
    /** The setting plugins.official_index can turn that one on. */
    official_available: boolean;
    status: MarketplaceRefreshStatus | "never_synced";
}

/**
 * Browse plugins. q is a substring match against the display name —
 * empty/undefined returns the latest of every plugin, sorted by name.
 */
export async function searchPlugins(q?: string): Promise<MarketplacePlugin[]> {
    const url = "/api/v1/marketplace/plugins" + (q ? `?q=${encodeURIComponent(q)}` : "");
    const r = await authJSON<{ plugins: MarketplacePlugin[] }>(url);
    return r.plugins ?? [];
}

/**
 * Full version history for one plugin id, newest-first.
 */
export async function pluginVersions(pluginID: string): Promise<MarketplacePlugin[]> {
    const r = await authJSON<{ versions: MarketplacePlugin[] }>(
        `/api/v1/marketplace/plugins/${encodeURIComponent(pluginID)}/versions`,
    );
    return r.versions ?? [];
}

/** What one version asks for, and the hash of the files the server read. */
export type MarketplaceBuild = api.MarketplaceBuildInfo;

/** Fetches one version, checks its signature and reads its manifest. */
export function inspectMarketplacePlugin(pluginID: string, version: string): Promise<MarketplaceBuild> {
    return authJSON<MarketplaceBuild>(
        `/api/v1/marketplace/plugins/${encodeURIComponent(pluginID)}/versions/${encodeURIComponent(version)}`,
        { waitMs: WAIT.host },
    );
}

/**
 * Whether there is an index, and the last-sync row: the literal string
 * `"never_synced"` when the catalog has never been refreshed.
 */
export function marketplaceStatus(): Promise<MarketplaceStatus> {
    return authJSON<MarketplaceStatus>("/api/v1/marketplace/status");
}

/** Turns the official directory on and fetches it. Needs admin:settings. It is on even if it
 *  cannot be fetched now: then the answer is null, and the status says why. */
export async function turnOnOfficialDirectory(): Promise<number | null> {
    await updateSetting("plugins.official_index", true);
    return refreshCatalog().catch(() => null);
}

/**
 * Force-refresh the catalog from the index URL. Admin-only on the
 * server. Returns the number of plugin-version rows landed.
 */
export async function refreshCatalog(): Promise<number> {
    const r = await authJSON<{ plugin_count: number }>("/api/v1/marketplace/refresh", {
        method: "POST",
        waitMs: WAIT.host,
    });
    return r.plugin_count;
}
