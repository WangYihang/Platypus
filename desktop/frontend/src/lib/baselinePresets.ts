// Baseline plugin presets — one-click bundles for the Enroll
// wizard's plugin picker. Operators rarely want to think in terms
// of individual plugin ids; they want to think in terms of intent
// ("I need to inspect this host", "I need to manage files",
// "I need shell"). Presets map intent → plugin IDs.
//
// Conventions:
//   · IDs are full reverse-DNS form so they round-trip into the
//     install bundle without any client-side prefixing.
//   · Each preset is a SUBSET of what the system catalog ships.
//     If a preset references a plugin the catalog doesn't have
//     (older server, slimmed publisher run), the wizard
//     gracefully filters it down to what's available.
//   · Presets are intentionally cumulative: "Process control"
//     includes everything in "Read-only inspection" + the process
//     bits, "Full" is every plugin. Operators stop at the lowest
//     tier that lets the host do what they need.
//
// Post-merge plugin layout (8 system plugins; was 14):
//   · sys-info            — host overview RPC + hostname
//   · sys-procs-linux     — process list RPC (linux only; the
//                           sys-procs-darwin / sys-procs-windows
//                           variants ship separately)
//   · sys-files-read      — list_dir + stat + file_read + file_scan
//                           + file_archive (every fs.read use)
//   · sys-files-write     — mkdir + chmod + delete + rename +
//                           file_write (every fs.write use)
//   · sys-process         — exec RPC + process_open stream
//                           (declares both `exec` and `process` caps)
//   · sys-security        — security scan RPCs
//   · sys-config-audit    — config-audit RPCs

import { t } from "@/i18n";

export interface BaselinePreset {
    id: string;
    label: string;
    summary: string;
    pluginIDs: readonly string[];
}

export const BASELINE_PRESETS: BaselinePreset[] = [
    {
        id: "minimal",
        get label() {
            return t("plugins:preset.label.minimal");
        },
        get summary() {
            return t("plugins:preset.summary.minimal");
        },
        pluginIDs: [],
    },
    {
        id: "read-only",
        get label() {
            return t("plugins:preset.label.read-only");
        },
        get summary() {
            return t("plugins:preset.summary.read-only");
        },
        pluginIDs: [
            "com.platypus.sys-info",
            "com.platypus.sys-procs-linux",
            "com.platypus.sys-files-read",
        ],
    },
    {
        id: "file-management",
        get label() {
            return t("plugins:preset.label.file-management");
        },
        get summary() {
            return t("plugins:preset.summary.file-management");
        },
        pluginIDs: [
            "com.platypus.sys-info",
            "com.platypus.sys-procs-linux",
            "com.platypus.sys-files-read",
            "com.platypus.sys-files-write",
        ],
    },
    {
        id: "operator",
        get label() {
            return t("plugins:preset.label.operator");
        },
        get summary() {
            return t("plugins:preset.summary.operator");
        },
        pluginIDs: [
            "com.platypus.sys-info",
            "com.platypus.sys-procs-linux",
            "com.platypus.sys-files-read",
            "com.platypus.sys-files-write",
            "com.platypus.sys-process",
        ],
    },
    {
        id: "security-audit",
        get label() {
            return t("plugins:preset.label.security-audit");
        },
        get summary() {
            return t("plugins:preset.summary.security-audit");
        },
        pluginIDs: [
            "com.platypus.sys-info",
            "com.platypus.sys-procs-linux",
            "com.platypus.sys-files-read",
            "com.platypus.sys-security",
            "com.platypus.sys-config-audit",
        ],
    },
    {
        id: "full",
        get label() {
            return t("plugins:preset.label.full");
        },
        get summary() {
            return t("plugins:preset.summary.full");
        },
        pluginIDs: [
            "com.platypus.sys-info",
            "com.platypus.sys-procs-linux",
            "com.platypus.sys-files-read",
            "com.platypus.sys-files-write",
            "com.platypus.sys-process",
            "com.platypus.sys-security",
            "com.platypus.sys-config-audit",
        ],
    },
];

// matchingPreset returns the preset whose pluginIDs (restricted to
// the catalog actually offers) exactly equal the operator's
// current selection. Used for visual highlighting — once they tick
// individual rows that don't add up to a preset, no card lights up.
export function matchingPreset(
    selected: string[],
    catalogIDs: Set<string>,
): BaselinePreset | null {
    const sel = new Set(selected);
    for (const p of BASELINE_PRESETS) {
        const expected = new Set(p.pluginIDs.filter((id) => catalogIDs.has(id)));
        if (expected.size !== sel.size) continue;
        let allMatch = true;
        for (const id of expected) {
            if (!sel.has(id)) {
                allMatch = false;
                break;
            }
        }
        if (allMatch) return p;
    }
    return null;
}
