// The shop has a plugin index of its own, for two plugins that only it needs. The built-in
// ones are in no index.

import type * as api from "@/lib/api/schema.gen";

import { hex } from "../world/random";
import { HOUR, MINUTE, ago } from "../world/time";
import { has } from "./pages";
import { type Routes, notFound } from "./server";

const REFRESHED = ago(9 * HOUR + 13 * MINUTE);
export const SHOP_KEY = hex("the key of the shop", 16).toUpperCase();

const PLUGINS: Omit<api.MarketplaceBuildInfo, "build_sha256" | "manifest_key_id" | "sig_file">[] = [
    {
        plugin_id: "com.example.shop-orders", name: "Shop orders", version: "1.4.0", author: "The shop", entry: "shop_orders.wasm",
        description: "How many orders wait, and how old the oldest one is, from the API of the shop on the same host.",
        capabilities: [{ family: "net.dial", hosts: ["127.0.0.1:8080"] }],
    },
    {
        plugin_id: "com.example.label-printer", name: "Label printer", version: "0.9.2", author: "The shop", entry: "label_printer.wasm",
        description: "The state of the label printer at a pickup point, and the jobs that wait for it.",
        capabilities: [{ family: "exec", commands: ["/usr/bin/lpstat"] }],
    },
];

type Plugin = (typeof PLUGINS)[number];
const hash = (p: Plugin) => hex(`${p.plugin_id} ${p.version}`, 64);

const row = ({ capabilities, ...p }: Plugin): api.PluginRow => ({
    plugin_id: p.plugin_id, name: p.name, version: p.version, latest_version: p.version, description: p.description, author: p.author, homepage: "", license: "", capabilities: capabilities.map((c) => c.family), publisher_key_id: SHOP_KEY, fetched_at_unix: REFRESHED,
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
        return { ...p, sig_file: `${p.entry}.minisig`, manifest_key_id: SHOP_KEY, publisher_key_id: SHOP_KEY, build_sha256: hash(p) };
    },
    "GET /api/v1/marketplace/status": status,
    "POST /api/v1/marketplace/refresh": () => ({ plugin_count: PLUGINS.length }),
};
