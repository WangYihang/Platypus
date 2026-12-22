import { toast } from "sonner";
import { create } from "zustand";

import type { Host } from "@/lib/api";
import { hostName } from "@/lib/hostName";
import type { Role } from "@/lib/roles";
import { hasRole } from "@/lib/roles";
import { rememberShell, rememberedShell } from "@/lib/terminalShells";
import { hostOnline } from "@/lib/time";

const MAX_SHELLS = 8;

export interface ShellEntry {
    id: string;
    projectID: string;
    host: Host;
    // The host's name, numbered from its second shell on.
    label: string;
    // Typed once, when the shell first opens.
    initialCommand?: string;
    // shell is the shell asked for ("" = the server's per-OS default, see
    // lib/terminalShells); startedShell is the one the server reports it
    // started, which for the default may be a fallback.
    shell: string;
    startedShell?: string;
}

export interface OpenShellInput {
    projectID: string;
    host: Host;
    initialCommand?: string;
    // Omitted, the host's remembered shell. Once it starts it becomes the
    // remembered one.
    shell?: string;
}

interface TerminalsState {
    shells: ShellEntry[];
    activeID: string | null;
    // The dock shows its content, not only its bar.
    open: boolean;
    maximized: boolean;
    // Goes up when the active terminal should take the keyboard.
    focus: number;
    openShell: (input: OpenShellInput) => void;
    closeShell: (id: string) => void;
    closeAll: () => void;
    activate: (id: string) => void;
    setOpen: (open: boolean) => void;
    setMaximized: (maximized: boolean) => void;
    // The one-shot command of a shell, which it then forgets.
    takeInitialCommand: (id: string) => string | undefined;
    setStartedShell: (id: string, shell: string) => void;
}

let counter = 0;

// useTerminals is every open shell and the state of the dock that shows
// them. The <Terminal>s, and with them the connections, live in the dock,
// which stays mounted while the page changes. Nothing here survives a
// reload: a shell starts only when someone asks for one.
export const useTerminals = create<TerminalsState>((set, get) => ({
    shells: [],
    activeID: null,
    open: false,
    maximized: false,
    focus: 0,
    openShell: ({ projectID, host, initialCommand, shell = rememberedShell(host.id) }) => {
        const { shells, focus } = get();
        if (shells.length >= MAX_SHELLS) {
            toast.warning(`Up to ${MAX_SHELLS} terminals can be open. Close one to open another.`);
            return;
        }
        const id = `shell-${++counter}`;
        const name = hostName(host);
        const taken = new Set(shells.map((s) => s.label));
        let label = name;
        for (let n = 2; taken.has(label); n++) label = `${name} (${n})`;
        set({
            shells: [...shells, { id, projectID, host, label, initialCommand, shell }],
            activeID: id,
            open: true,
            focus: focus + 1,
        });
    },
    closeShell: (id) =>
        set(({ shells, activeID, open, maximized }) => {
            const rest = shells.filter((s) => s.id !== id);
            return {
                shells: rest,
                activeID: activeID === id ? (rest.at(-1)?.id ?? null) : activeID,
                open: open && rest.length > 0,
                maximized: maximized && rest.length > 0,
            };
        }),
    closeAll: () => set({ shells: [], activeID: null, open: false, maximized: false }),
    activate: (id) => set(({ focus }) => ({ activeID: id, open: true, focus: focus + 1 })),
    setOpen: (open) => set(({ focus, maximized }) => ({ open, maximized: open && maximized, focus: focus + 1 })),
    setMaximized: (maximized) => set(({ focus }) => ({ maximized, open: true, focus: focus + 1 })),
    takeInitialCommand: (id) => {
        const command = get().shells.find((s) => s.id === id)?.initialCommand;
        if (command) patch(set, id, { initialCommand: undefined });
        return command;
    },
    // A shell becomes the host's remembered choice only once it has
    // started, so a picked shell the host lacks is never remembered.
    setStartedShell: (id, startedShell) => {
        const entry = get().shells.find((s) => s.id === id);
        if (entry) rememberShell(entry.host.id, entry.shell);
        patch(set, id, { startedShell });
    },
}));

function patch(set: (f: (s: TerminalsState) => Partial<TerminalsState>) => void, id: string, change: Partial<ShellEntry>) {
    set(({ shells }) => ({ shells: shells.map((s) => (s.id === id ? { ...s, ...change } : s)) }));
}

// whyNoTerminal says why the caller cannot open a terminal on host, or
// nothing when they can.
export function whyNoTerminal(host: Host, role: Role | undefined): string | undefined {
    if (!hasRole(role, "operator")) return "You need the operator role to open a terminal";
    if (host.approval_status === "pending") return "Approve the host first";
    if (!hostOnline(host) || !host.agent_id) return "The host is offline";
    return undefined;
}
