import { inDesktopApp } from "@/platform/desktop";

export interface Shortcut {
    /** "Mod" is Cmd on a Mac and Ctrl elsewhere. Several keys do the same, or are the ones of one text. */
    keys: readonly string[];
    /** Also in the desktop app, which has no browser that keeps these for itself. */
    app?: readonly string[];
    /** "fields": also while somebody types and in dialogs. "everywhere": in a terminal too.
     *  By default a key that is typed there does nothing else. */
    reach?: "fields" | "everywhere";
}

// Every shortcut. What handles one, names its keys or lists them reads them here.
// The texts of the overview are those of the same names in shortcuts.json.
const LIST = {
    "list.move": { keys: ["ArrowUp", "ArrowDown"] },
    "list.ends": { keys: ["Home", "End"] },
    "list.open": { keys: ["Enter"] },
    "list.select": { keys: ["Space"] },
    "files.up": { keys: ["Backspace"] },
    "files.back": { keys: ["Alt+ArrowLeft"] },
    "files.forward": { keys: ["Alt+ArrowRight"] },
    "files.path": { keys: ["Mod+L"] },
    "files.search": { keys: ["Mod+F"] },
    "files.selectAll": { keys: ["Mod+A"] },
    // Chrome, Edge and Firefox open windows with Ctrl+N and Ctrl+Shift+N.
    "files.newFolder": { keys: ["Alt+N"], app: ["Mod+N"] },
    "files.rename": { keys: ["F2"] },
    "files.delete": { keys: ["Delete"] },
    "files.preview": { keys: ["Space"] },
    "files.closePreview": { keys: ["Escape"] },
    "files.reload": { keys: ["F5"] },
    "files.save": { keys: ["Mod+S"], reach: "fields" },
    "map.move": { keys: ["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"] },
    "map.zoomIn": { keys: ["+", "="] },
    "map.zoomOut": { keys: ["-"] },
    "map.whole": { keys: ["0"] },
    // Browsers have Ctrl with these for their own tabs.
    "tabs.previous": { keys: ["Alt+PageUp"], reach: "fields" },
    "tabs.next": { keys: ["Alt+PageDown"], reach: "fields" },
    "tabs.close": { keys: ["Alt+W"] },
    "general.overview": { keys: ["?"] },
    "general.palette": { keys: ["Mod+K"], reach: "fields" },
    "general.search": { keys: ["/"] },
    // As in VS Code. Cmd+` is left alone: it switches windows on a Mac.
    "general.terminal": { keys: ["Ctrl+`"], reach: "everywhere" },
    "general.closeTransfers": { keys: ["Escape"] },
    // Browsers have Ctrl or Cmd with a number for their tabs.
    "general.server": { keys: ["Alt+1-9"], app: ["Mod+1-9"], reach: "fields" },
} as const satisfies Record<string, Shortcut>;

export type ShortcutID = keyof typeof LIST;
export type ShortcutGroup = ShortcutID extends `${infer Group}.${string}` ? Group : never;

export const SHORTCUTS: Readonly<Record<ShortcutID, Shortcut>> = LIST;

/** The keys of a shortcut in this program. */
export function keysOf(id: ShortcutID): readonly string[] {
    const { keys, app = [] } = SHORTCUTS[id];
    return inDesktopApp() ? [...keys, ...app] : keys;
}
