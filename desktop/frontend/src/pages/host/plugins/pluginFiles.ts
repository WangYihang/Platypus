// The files of a plugin an operator built and signed (#509), as picked
// or dropped in the "Install from files" dialog. Recognised by
// extension, so one multi-file pick or one drop can carry all of them.

import { t } from "@/i18n";

export type PluginFileSlot = "manifest" | "wasm" | "signature" | "pubkey";

export type PluginFiles = Partial<Record<PluginFileSlot, File>>;

/** Display order and labels of the slots. */
export const PLUGIN_FILE_SLOTS: { slot: PluginFileSlot; label: string; hint: string }[] = [
    {
        slot: "manifest",
        get label() {
            return t("plugins:files.manifest");
        },
        hint: "plugin.yaml",
    },
    {
        slot: "wasm",
        get label() {
            return t("plugins:files.plugin");
        },
        hint: "<name>.wasm", // i18n-ignore: a file name
    },
    {
        slot: "signature",
        get label() {
            return t("plugins:files.signature");
        },
        hint: "<name>.wasm.minisig", // i18n-ignore: a file name
    },
    {
        slot: "pubkey",
        get label() {
            return t("plugins:files.publisherKey");
        },
        get hint() {
            return t("plugins:files.keyFrom");
        },
    },
];

/** Extensions the file picker offers. */
export const PLUGIN_FILE_ACCEPT = ".yaml,.yml,.wasm,.minisig,.pub";

/** The slot a file fills, or null when it is none of the four. */
export function slotOf(name: string): PluginFileSlot | null {
    const n = name.toLowerCase();
    if (n.endsWith(".yaml") || n.endsWith(".yml")) return "manifest";
    if (n.endsWith(".wasm")) return "wasm";
    if (n.endsWith(".minisig")) return "signature";
    if (n.endsWith(".pub")) return "pubkey";
    return null;
}

/**
 * addPluginFiles merges newly picked files into the selection: a file
 * replaces the one in its slot, so the operator can pick the four in
 * one go or one at a time. Files of no slot come back in `ignored`.
 */
export function addPluginFiles(
    current: PluginFiles,
    files: File[],
): { files: PluginFiles; ignored: string[] } {
    const next: PluginFiles = { ...current };
    const ignored: string[] = [];
    for (const f of files) {
        const slot = slotOf(f.name);
        if (slot) next[slot] = f;
        else ignored.push(f.name);
    }
    return { files: next, ignored };
}

/** Slots still empty. */
export function missingSlots(files: PluginFiles): PluginFileSlot[] {
    return PLUGIN_FILE_SLOTS.map((s) => s.slot).filter((s) => !files[s]);
}

/** A file's bytes. File.arrayBuffer is missing from some test DOMs,
 *  so fall back to FileReader. */
export async function fileBytes(f: Blob): Promise<Uint8Array> {
    if (typeof f.arrayBuffer === "function") {
        return new Uint8Array(await f.arrayBuffer());
    }
    return new Promise((resolve, reject) => {
        const r = new FileReader();
        r.onload = () => resolve(new Uint8Array(r.result as ArrayBuffer));
        r.onerror = () => reject(r.error);
        r.readAsArrayBuffer(f);
    });
}
