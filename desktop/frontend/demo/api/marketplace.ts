// The world has a plugin index of its own, for plugins that only it needs. The built-in
// ones are in no index.

import type * as api from "@/lib/api/schema.gen";

import { world } from "../world/current";
import { hex } from "../world/random";
import { HOUR, MINUTE, ago } from "../world/time";
import { has } from "./pages";
import { type Routes, notFound } from "./server";

const REFRESHED = ago(9 * HOUR + 13 * MINUTE);
export const INDEX_KEY = hex(world.index.author, 16).toUpperCase();

const PLUGINS = world.index.plugins.map(({ id, ...p }) => ({ ...p, plugin_id: id, author: world.index.author }));

type Plugin = (typeof PLUGINS)[number];
const hash = (p: Plugin) => hex(`${p.plugin_id} ${p.version}`, 64);

const row = ({ capabilities, ...p }: Plugin): api.PluginRow => ({
    plugin_id: p.plugin_id, name: p.name, version: p.version, latest_version: p.version, description: p.description, author: p.author, homepage: "", license: "", capabilities: capabilities.map((c) => c.family), publisher_key_id: INDEX_KEY, fetched_at_unix: REFRESHED,
    signature_url: "", wasm_url: "", wasm_sha256_hex: hash({ ...p, capabilities }),
});

function pluginOf(id = ""): Plugin {
    const found = PLUGINS.find((p) => p.plugin_id === id);
    if (!found) throw notFound("plugin");
    return found;
}

const status = () => ({ configured: true, official: false, official_available: false, status: { index_url: "https://plugins.example.com/index.json", last_fetched_unix: REFRESHED, last_status: "ok", plugin_count: PLUGINS.length } });

export const marketplaceRoutes: Routes = {
    "GET /api/v1/marketplace/plugins": ({ query }) => ({ plugins: PLUGINS.filter((p) => has(query, p.name, p.plugin_id, p.description)).map(row) }),
    "GET /api/v1/marketplace/plugins/:plugin/versions": ({ at }) => ({ versions: [row(pluginOf(at.plugin))] }),
    "GET /api/v1/marketplace/plugins/:plugin/versions/:version": ({ at }): api.MarketplaceBuildInfo => {
        const p = pluginOf(at.plugin);
        return { ...p, sig_file: `${p.entry}.minisig`, manifest_key_id: INDEX_KEY, publisher_key_id: INDEX_KEY, build_sha256: hash(p) };
    },
    "GET /api/v1/marketplace/status": status,
    "POST /api/v1/marketplace/refresh": () => ({ plugin_count: PLUGINS.length }),
};
