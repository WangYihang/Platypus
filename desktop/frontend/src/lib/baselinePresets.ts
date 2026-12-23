// Sets of plugins for the wizard, by what one wants to do with the host. Plugins that the
// server does not have are left out.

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
