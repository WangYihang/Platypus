import { useCallback, useEffect, useState } from "react";

// What only this browser keeps, in localStorage under "platypus.pref.". Every preference
// has a default and is plain JSON.
//
// A write also fires an event of our own, as `storage` events reach only other tabs.

const PREFIX = "platypus.pref.";
const LOCAL_EVENT = "platypus.pref-change";

export interface PreferenceDefs {
    // --- Display
    "ui.density": "comfortable" | "compact";
    // The columns a user showed or hid, by table and column id; a column
    // that is not here is as the table defines it.
    "ui.tables.columns": Record<string, Record<string, boolean>>;
    // The map of the hosts: flat, or a globe.
    "ui.hosts.map": "flat" | "globe";
    // How much of the width the left one of two hosts side by side has, in percent.
    "ui.hosts.pairWidth": number;
    // What the Overview shows of the hosts; auto is by where they are. Up to
    // v2.2 it was "map" or "topology"; "map" is read as auto.
    "ui.overview.hosts": "auto" | "map" | "flat" | "globe" | "topology";
    // Which tab Help shows of code in several languages; the first until one is chosen.
    "ui.codeLanguage": string;
    "ui.activities.defaultRange": "24h" | "7d" | "30d" | "all";
    "ui.files.viewMode": "list" | "grid";
    "ui.files.previewOpen": boolean;
    // When true, dotfiles (".git", ".bashrc", …) appear in the
    // listing. Default `false` to match the muscle-memory of `ls`,
    // Finder, and most file managers — the explorer's toolbar
    // exposes a one-click toggle when the user wants them back.
    "ui.files.showHidden": boolean;
    // When true (default), directories always sort above files
    // regardless of the active sort key. Mirrors the convention
    // every desktop file manager uses since classic Finder. Power
    // users who want a strict alphabetical merge can flip it off.
    "ui.files.foldersFirst": boolean;
    // Persisted list-view column widths so a user who tightens the
    // Modified column doesn't have to redo it every session. Keyed
    // by FileTable column id; missing keys fall back to the table's
    // default sizing.
    "ui.files.columnWidths": Record<string, number>;
    // Move-to-Trash semantics: when true, the Delete action does a
    // best-effort `mv` into a per-host trash dir instead of a hard
    // unlink. The destination is a fixed root chosen for being on
    // the same default volume as $HOME on most distros so a rename
    // stays cheap. See trash.ts for the resolution rules.
    "ui.files.useTrash": boolean;
    // Entries per page in the file browser (#414). One of
    // FILE_PAGE_SIZES; the agent pages the directory, so only one
    // page is ever rendered.
    "ui.files.pageSize": 100 | 200 | 500;

    // --- Terminal
    "terminal.fontSize": number;
    "terminal.cursorBlink": boolean;
    "terminal.scrollback": number;
    // Height of the open terminal dock, in pixels.
    "terminal.dockHeight": number;

    // --- Behaviour
    "ui.confirmDelete": boolean;
    // Whether "/" and "?" do something on every page. Who dictates may press them unawares.
    "ui.singleKeys": boolean;
    // Addresses of a server that its administrator uses and agents are not to.
    "ui.otherServerAddresses": string[];

    // --- Notifications
    // Show a browser desktop notification when an approved host comes
    // online. Only takes effect while a Platypus tab is open and the
    // browser has granted Notification permission (phase 1; background
    // Web Push is tracked separately).
    "notifications.hostOnline": boolean;
}

const DEFAULTS: PreferenceDefs = {
    // Compact is the default at the *project level* — file lists,
    // host tables, and audit feeds all routinely show hundreds of
    // rows, and operators almost always want max density. The
    // Preferences UI lets a user flip to "comfortable" once.
    "ui.density": "compact",
    "ui.tables.columns": {},
    "ui.hosts.map": "flat",
    "ui.hosts.pairWidth": 50,
    "ui.overview.hosts": "auto",
    "ui.codeLanguage": "",
    "ui.activities.defaultRange": "7d",
    "ui.files.viewMode": "list",
    "ui.files.previewOpen": true,
    "ui.files.showHidden": false,
    "ui.files.foldersFirst": true,
    "ui.files.columnWidths": {},
    "ui.files.useTrash": false,
    "ui.files.pageSize": 200,
    "terminal.fontSize": 13,
    "terminal.cursorBlink": true,
    "terminal.scrollback": 5000,
    "terminal.dockHeight": 244,
    "ui.confirmDelete": true,
    "ui.singleKeys": true,
    "ui.otherServerAddresses": [],
    "notifications.hostOnline": false,
};

function storageKey<K extends keyof PreferenceDefs>(k: K): string {
    return PREFIX + k;
}

function emitLocalChange(key: keyof PreferenceDefs) {
    try {
        window.dispatchEvent(
            new CustomEvent(LOCAL_EVENT, { detail: { key } }),
        );
    } catch {
        // SSR / non-DOM environment — nothing to notify.
    }
}

export function readPreference<K extends keyof PreferenceDefs>(
    key: K,
): PreferenceDefs[K] {
    try {
        const raw = localStorage.getItem(storageKey(key));
        if (raw === null) return DEFAULTS[key];
        return JSON.parse(raw) as PreferenceDefs[K];
    } catch {
        return DEFAULTS[key];
    }
}

export function writePreference<K extends keyof PreferenceDefs>(
    key: K,
    value: PreferenceDefs[K],
): void {
    try {
        localStorage.setItem(storageKey(key), JSON.stringify(value));
        emitLocalChange(key);
    } catch {
        // Quota / private mode — silently drop.
    }
}

export function resetPreference<K extends keyof PreferenceDefs>(key: K): void {
    try {
        localStorage.removeItem(storageKey(key));
        emitLocalChange(key);
    } catch {
        // ignore
    }
}

// usePreference is the React hook. The state slot is rehydrated from
// localStorage on first render and stays in sync with cross-tab
// `storage` events plus same-tab CustomEvents emitted by writePreference.
export function usePreference<K extends keyof PreferenceDefs>(
    key: K,
): [PreferenceDefs[K], (next: PreferenceDefs[K]) => void, () => void] {
    const [value, setValue] = useState<PreferenceDefs[K]>(() =>
        readPreference(key),
    );

    useEffect(() => {
        const onStorage = (e: StorageEvent) => {
            if (e.key === storageKey(key)) {
                setValue(readPreference(key));
            }
        };
        const onLocal = (e: Event) => {
            const ce = e as CustomEvent<{ key: string }>;
            if (ce.detail?.key === key) {
                setValue(readPreference(key));
            }
        };
        window.addEventListener("storage", onStorage);
        window.addEventListener(LOCAL_EVENT, onLocal as EventListener);
        return () => {
            window.removeEventListener("storage", onStorage);
            window.removeEventListener(LOCAL_EVENT, onLocal as EventListener);
        };
    }, [key]);

    const set = useCallback(
        (next: PreferenceDefs[K]) => {
            writePreference(key, next);
        },
        [key],
    );

    const reset = useCallback(() => {
        resetPreference(key);
    }, [key]);

    return [value, set, reset];
}

export const preferenceDefaults = DEFAULTS;
