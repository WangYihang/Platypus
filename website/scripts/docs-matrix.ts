#!/usr/bin/env node
// Writes the table of docs/plugins/CROSS_PLATFORM.md from the manifests and
// the platforms.yaml files. `pnpm check` fails when the table is out of date.
import { readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { type Os, REPO } from "../src/lib/data.ts";
import { OS, type Row, groups } from "../src/lib/matrix.ts";
import { keys } from "../src/lib/util.ts";
import { short } from "./plugins.ts";

const FILE = path.join(REPO, "docs/plugins/CROSS_PLATFORM.md");
const START = "<!-- matrix: written by `pnpm docs:matrix` in website/, do not edit -->\n", END = "<!-- /matrix -->";

function table() {
    const rows = groups.flatMap((g) => g.rows).filter((r) => r.plugins.length);
    const cell = (r: Row, os: Os) => r.plugins.filter((p) => p.os.length === 0 || p.os.includes(os)).map((p) => {
        const methods = [...(p.manifest.rpc ?? []), ...(p.manifest.streams ?? [])].map((m) => `\`${m.name}\``);
        const reads = (p.platforms.reads ?? "").replace(/\s+/g, " ").trim().replaceAll("|", "\\|");
        return `**${short(p.id)}**${p.platforms.optional ? ", not installed by default" : ""}: ${methods.join(", ")}. ${reads}`.trim();
    }).join("<br>") || "—";
    const systems = keys(OS);
    return [["", ...systems.map((os) => OS[os])], ["", ...systems].map(() => "---"), ...rows.map((r) => {
        const cells = systems.map((os) => cell(r, os));
        // One plugin for every system is described once.
        return [r.title, ...cells.map((c, i) => (i && c !== "—" && c === cells[0] ? "the same" : c))];
    })].map((cols) => `| ${cols.join(" | ")} |\n`).join("");
}

// docsMatrix returns whether the file was up to date, and updates it on demand.
export function docsMatrix(write = false) {
    const text = readFileSync(FILE, "utf8"), from = text.indexOf(START) + START.length, to = text.indexOf(END);
    if (from < START.length || to < from) throw new Error(`${FILE} has lost the marks around its table`);
    const next = `${text.slice(0, from)}\n${table()}\n${text.slice(to)}`;
    if (write && next !== text) writeFileSync(FILE, next);
    return next === text;
}

if (import.meta.main ?? process.argv[1] === import.meta.filename) docsMatrix(true);
