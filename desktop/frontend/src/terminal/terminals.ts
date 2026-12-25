import { toast } from "sonner";
import { create } from "zustand";

import type { Host } from "@/lib/api";
import { hostName } from "@/lib/hostName";
import type { HostActPayload } from "@/lib/notify";
import type { Access } from "@/lib/permissions";
import { DEFAULT_SHELL, rememberShell, rememberedShell } from "@/lib/terminalShells";
import { hostOnline } from "@/lib/time";
import { isPhone } from "@/lib/useMediaQuery";
import { type ShownAct, withAct, withEnd } from "@/share/acts";
import type { OwnShare } from "@/share/owner";
import { t } from "@/i18n";

const MAX_SHELLS = 8;

export interface ShellContainer {
    id: string;
    name: string;
}

/** Why a terminal is over whose tab stays. */
export type Over = "restarted" | "lost" | "notOpened";

export interface ShellEntry {
    id: string;
    projectID: string;
    host: Host;
    // The container that the shell runs in; without it, the host itself.
    container?: ShellContainer;
    // The name of the container and the host's, numbered from the second shell on.
    label: string;
    // Where to go, once, when the shell has started.
    initialDir?: string;
    // shell is the shell asked for ("" = the server's per-OS default, see
    // lib/terminalShells); startedShell is the one the server reports it
    // started, which for the default may be a fallback.
    shell: string;
    startedShell?: string;
    // What the server says of the recording: "on", "off" or "failed". A server
    // before v2.2.0 says nothing.
    recording?: string;
    // Who looks on. Nothing while the server cannot be asked.
    share?: OwnShare;
    // What others did to the host meanwhile, until it is closed.
    acts?: ShownAct[];
    /** The user of the host that it runs as, if the role names one. */
    hostUser?: string;
    /** It has ended, and the tab still shows what it wrote. */
    over?: Over;
    /** The id of the first terminal in this tab, if this is a later one. */
    first?: string;
}

export interface OpenShellInput {
    projectID: string;
    host: Host;
    container?: ShellContainer;
    initialDir?: string;
    // Omitted, the default in a container, and on a host the host's
    // remembered shell. Once it starts it becomes the remembered one.
    shell?: string;
}

/** The two parts of the dock. */
export type DockPart = "terminal" | "log";

/** A host whose log the dock can show. */
export interface LogHost {
    id: string;
    projectID: string;
    name: string;
}

export const logHost = (h: Host): LogHost => ({ id: h.id, projectID: h.project_id, name: hostName(h) });

/** The log that the dock shows. */
export interface ShownLog {
    /** The host whose page was open last, or the one chosen since. */
    host?: LogHost;
    /** PREPARATION, AGENT, or the ID of a plugin. */
    channel: string;
    /** The preparation to begin at, instead of at the end. */
    round?: string;
}

/** The first of the channels: what was installed on the host. */
export const PREPARATION = "preparation";
/** The second: what the agent itself wrote. */
export const AGENT = "agent";

interface TerminalsState {
    shells: ShellEntry[];
    activeID: string | null;
    part: DockPart;
    log: ShownLog;
    // The dock shows its content, not only its bar.
    open: boolean;
    maximized: boolean;
    // Goes up when the active terminal should take the keyboard.
    focus: number;
    openShell: (input: OpenShellInput) => void;
    closeShell: (id: string) => void;
    // It is over, but its tab stays.
    endShell: (id: string, over: Over) => void;
    // Puts a new shell of the same kind into the tab of one that is over.
    startAgain: (id: string) => void;
    closeAll: () => void;
    activate: (id: string) => void;
    // Shows a part of the dock.
    showPart: (part: DockPart) => void;
    showLog: (log?: Partial<ShownLog>) => void;
    // The page of a host is open: the log is that host's from now on.
    seeHost: (host: LogHost) => void;
    setOpen: (open: boolean) => void;
    setMaximized: (maximized: boolean) => void;
    // The directory a shell is to go to, which it then forgets.
    takeInitialDir: (id: string) => string | undefined;
    setStartedShell: (id: string, shell: string) => void;
    setRecording: (id: string, recording: string) => void;
    setShare: (id: string, share: OwnShare | undefined) => void;
    addAct: (act: HostActPayload) => void;
    endAct: (act: HostActPayload) => void;
    closeActs: (id: string) => void;
    setHostUser: (id: string, hostUser: string) => void;
}

let counter = 0;

// useTerminals is every open shell and the state of the dock that shows
// them. The <Terminal>s, and with them the connections, live in the dock,
// which stays mounted while the page changes. Nothing here survives a
// reload: a shell starts only when someone asks for one.
export const useTerminals = create<TerminalsState>((set, get) => ({
    shells: [],
    activeID: null,
    part: "terminal",
    log: { channel: PREPARATION },
    open: false,
    maximized: false,
    focus: 0,
    openShell: ({ projectID, host, container, initialDir, shell = container ? DEFAULT_SHELL : rememberedShell(host.id) }) => {
        const { shells, focus } = get();
        if (shells.length >= MAX_SHELLS) {
            toast.warning(t("layout:terminal.tooMany", { n: MAX_SHELLS }));
            return;
        }
        const id = `shell-${++counter}`;
        const name = container ? `${container.name} · ${hostName(host)}` : hostName(host);
        const taken = new Set(shells.map((s) => s.label));
        let label = name;
        for (let n = 2; taken.has(label); n++) label = `${name} (${n})`;
        set({
            shells: [...shells, { id, projectID, host, container, label, initialDir, shell }],
            activeID: id,
            part: "terminal",
            open: true,
            focus: focus + 1,
        });
    },
    closeShell: (id) =>
        set(({ shells, activeID, open, maximized, part }) => {
            const rest = shells.filter((s) => s.id !== id);
            const shows = rest.length > 0 || part === "log";
            return {
                shells: rest,
                activeID: activeID === id ? (rest.at(-1)?.id ?? null) : activeID,
                open: open && shows,
                maximized: maximized && shows,
            };
        }),
    endShell: (id, over) => patch(set, id, { over, share: undefined }),
    startAgain: (id) => {
        const old = get().shells.find((s) => s.id === id);
        if (!old?.over) return;
        const { projectID, host, container, label, shell, first = old.id } = old;
        const next = `shell-${++counter}`;
        set(({ shells }) => ({ shells: shells.map((s) => (s === old ? { id: next, first, projectID, host, container, label, shell } : s)) }));
        get().activate(next);
    },
    closeAll: () => set({ shells: [], activeID: null, part: "terminal", log: { channel: PREPARATION }, open: false, maximized: false }),
    activate: (id) => set(({ focus }) => ({ activeID: id, part: "terminal", open: true, focus: focus + 1 })),
    // On a phone half of the page would hold six lines.
    showPart: (part) => set(({ focus, maximized }) => ({ part, open: true, maximized: maximized || (part === "log" && isPhone()), focus: focus + 1 })),
    showLog: ({ channel = PREPARATION, ...log } = {}) => {
        set({ log: { channel, ...log } });
        get().showPart("log");
    },
    seeHost: (host) => set(({ log }) => ({ log: log.host?.id === host.id ? { ...log, host } : { host, channel: log.channel } })),
    setOpen: (open) => set(({ focus, maximized }) => ({ open, maximized: open && maximized, focus: focus + 1 })),
    setMaximized: (maximized) => set(({ focus }) => ({ maximized, open: true, focus: focus + 1 })),
    takeInitialDir: (id) => {
        const dir = get().shells.find((s) => s.id === id)?.initialDir;
        if (dir) patch(set, id, { initialDir: undefined });
        return dir;
    },
    // A shell becomes the host's remembered choice only once it has
    // started, so a picked shell the host lacks is never remembered.
    setStartedShell: (id, startedShell) => {
        const entry = get().shells.find((s) => s.id === id);
        if (entry && !entry.container) rememberShell(entry.host.id, entry.shell);
        patch(set, id, { startedShell });
    },
    setRecording: (id, recording) => patch(set, id, { recording }),
    setShare: (id, share) => patch(set, id, { share }),
    addAct: (act) =>
        set(({ shells }) => ({
            shells: shells.map((s) => (s.host.id === act.host_id ? { ...s, acts: withAct(s.acts, act) } : s)),
        })),
    endAct: (act) => set(({ shells }) => ({ shells: shells.map((s) => (s.acts ? { ...s, acts: withEnd(s.acts, act) } : s)) })),
    closeActs: (id) => patch(set, id, { acts: undefined }),
    setHostUser: (id, hostUser) => patch(set, id, { hostUser }),
}));

function patch(set: (f: (s: TerminalsState) => Partial<TerminalsState>) => void, id: string, change: Partial<ShellEntry>) {
    set(({ shells }) => ({ shells: shells.map((s) => (s.id === id ? { ...s, ...change } : s)) }));
}

/** How many terminals there are to lose. */
export const running = (s: Pick<TerminalsState, "shells">) => s.shells.filter((shell) => !shell.over).length;

// whyNoTerminal says why the caller cannot open a terminal on host, or
// nothing when they can.
export function whyNoTerminal(host: Host, access: Access): string | undefined {
    if (!access.can("hosts:exec")) return access.need("hosts:exec");
    if (host.approval_status === "pending") return t("layout:terminal.notApproved");
    if (!hostOnline(host) || !host.agent_id) return t("layout:terminal.hostOffline");
    return undefined;
}
