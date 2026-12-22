// The plugin directory: the plugins that come with the server, and the packages
// of the marketplace index. The permissions shown come from the manifest inside
// each package, in the words of the web UI (desktop/frontend/src/lib/capabilities.ts).
import path from "node:path";
import { readTree } from "../../scripts/plugins.mjs";
import { OS, plugins as builtin, rows, short, targets } from "./matrix.mjs";
import { capabilityMeta, sortCapabilities } from "../../../desktop/frontend/src/lib/capabilities.ts";

const CATEGORY = { Core: "Core", "Look at a host": "Look", "Manage a host": "Manage", "Audit a host": "Audit" };

// The first sentence of a description, for a list.
const first = (text) => text.replace(/\s+/g, " ").trim().match(/^.*?\.(?=\s|$)/)?.[0] ?? text;

// Joins the lines an author wrapped; lists and blank lines stay.
const unwrap = (text) => text.trim().replace(/([^\n])\n(?!\s*(\n|[-*] |\d+\. ))\s*/g, "$1 ");

function permissions(manifest) {
    const caps = Object.entries(manifest.capabilities ?? {}).filter(([, v]) => v);
    return sortCapabilities(caps.map(([family, spec]) => ({ family, scope: Object.values(typeof spec === "object" ? spec : {}).flat() })))
        .map((c) => ({ ...c, ...capabilityMeta(c.family) }));
}

function entry(p) {
    const m = p.manifest;
    const mine = rows.filter((r) => r.plugins.some((q) => q.id === p.id));
    return {
        id: p.id, name: m.name.replace(/ \((system|linux|darwin|windows)\)$/, ""), version: p.version, versions: p.versions,
        builtin: Boolean(p.builtin), example: !p.builtin, os: p.os, license: m.license, author: m.author?.name, keyID: m.signature?.key_id,
        homepage: m.homepage, description: unwrap(m.description),
        // What somebody gets out of it, else what the author says.
        summary: p.builtin && mine.length ? mine.map((r) => r.title).join(", ") : first(m.description),
        reads: p.platforms?.reads, needs: p.platforms?.needs ?? [],
        category: p.builtin ? (CATEGORY[mine[0]?.group] ?? "Other") : "Examples",
        rows: mine, permissions: permissions(m),
        where: p.os.length ? p.os.map((o) => OS[o]).join(", ") : p.builtin ? targetsOf(mine) : "Not stated",
    };
}

// A manifest without os_targets says nothing, so the matrix answers for it.
function targetsOf(mine) {
    const ok = Object.keys(OS).filter((os) => mine.some((r) => targets.some((t) => t.os === os && r.cells[t.id].status !== "none")));
    return ok.map((o) => OS[o]).join(", ");
}

const packages = readTree(path.join(process.cwd(), ".packages"));
export const directory = [...packages, ...builtin].map(entry);
export { short };
