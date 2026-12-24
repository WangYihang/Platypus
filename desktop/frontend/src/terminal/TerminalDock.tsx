import { ChevronDown, ChevronUp, Container, Maximize2, Minimize2, TerminalSquare, X } from "lucide-react";
import { useQuery } from "@tanstack/react-query";
import {
    type KeyboardEvent as ReactKeyboardEvent,
    Suspense,
    useCallback,
    useEffect,
    useRef,
    useState,
} from "react";

import ConfirmDialog from "@/components/ConfirmDialog";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useShell } from "@/layout/ProjectShell";
import { useRouteHost } from "@/layout/useRouteHost";
import { focusOr, lastUsed } from "@/lib/returnFocus";
import { type Host, listRecordings } from "@/lib/api";
import { cn } from "@/lib/cn";
import { hostName } from "@/lib/hostName";
import { preferenceDefaults, usePreference } from "@/lib/preferences";
import { qk } from "@/lib/queryKeys";
import { shellName } from "@/lib/terminalShells";
import { useAccess } from "@/lib/useAccess";
import { useSeamDrag } from "@/lib/useSeamDrag";
import { NOT_OF_PAGE } from "@/lib/refreshPage";

import NewTerminalButton from "./NewTerminalButton";
import { reportTerminalEnd } from "./reportTerminalEnd";
import { type ShellEntry, useTerminals, whyNoTerminal } from "./terminals";
import { lazyPart } from "@/components/lazyPart";
import { useT } from "@/i18n";

// xterm is large, and most visits open no terminal.
const Terminal = lazyPart(() => import("@/pages/Terminal"));

// Below this an open terminal has fewer rows than the shell is told (see
// MIN_TERM_ROWS in pages/Terminal).
const MIN_HEIGHT = 230;
const KEY_STEP = 24;
const clampHeight = (h: number) => Math.round(Math.max(MIN_HEIGHT, Math.min(window.innerHeight * 0.8, h)));

// The dock's shortcut, like VS Code's. The character, not the key: where
// it is typed with another key, the key above Tab belongs to the shell.
// Cmd+` is left alone, it switches windows on a Mac.
const isDockKey = (e: KeyboardEvent) => e.ctrlKey && !e.altKey && !e.metaKey && e.key === "`";

// TerminalDock is the bar at the bottom with the open terminals. It sits
// beside the page, not in it, so a shell outlives navigation; collapsing
// it hides the terminals and keeps them running. Opening it starts no
// shell. On a page without a host it shows only while it has something.
export default function TerminalDock() {
    const t = useT();
    const { shells, activeID, open, maximized, closeAll } = useTerminals();
    const { project } = useShell();
    const { host } = useRouteHost();
    const access = useAccess(project?.id);
    const [height, setHeight] = usePreference("terminal.dockHeight");
    const dock = useRef<HTMLElement>(null);
    const toggle = useDockToggle(dock);

    // Without the dock there are no connections: signed out, say.
    useEffect(() => closeAll, [closeAll]);

    const offered = host && access.can("hosts:exec") && host.approval_status !== "pending";
    if (!open && shells.length === 0 && !offered) return null;
    const empty = shells.length === 0;
    const why = host && whyNoTerminal(host, access);

    return (
        <section
            ref={dock}
            aria-label={t("terminal:terminal")}
            data-testid="terminal-dock"
            data-open={open}
            className={cn("relative flex shrink-0 flex-col border-t border-border bg-rail", maximized && "min-h-0 flex-1")}
            style={open && !maximized ? { height, maxHeight: "80%" } : undefined}
        >
            {open && !maximized && <DockSeam dock={dock} height={height} setHeight={setHeight} />}
            {empty ? (
                <EmptyDock host={host} why={why} open={open} toggle={toggle} />
            ) : (
                <DockTabs shells={shells} activeID={activeID} open={open}>
                    <DockControls open={open} maximized={maximized} toggle={toggle} />
                </DockTabs>
            )}
        </section>
    );
}

// DockSeam is the upper edge, which sets the dock's height.
function DockSeam({
    dock,
    height,
    setHeight,
}: {
    dock: React.RefObject<HTMLElement | null>;
    height: number;
    setHeight: (height: number) => void;
}) {
    const t = useT();
    const onDrag = useSeamDrag((e) => {
        const bottom = dock.current?.getBoundingClientRect().bottom;
        if (bottom !== undefined) setHeight(clampHeight(bottom - e.clientY));
    });
    const onKey = (e: ReactKeyboardEvent) => {
        const step = { ArrowUp: KEY_STEP, ArrowDown: -KEY_STEP }[e.key];
        if (!step) return;
        e.preventDefault();
        setHeight(clampHeight(height + step));
    };
    return (
        <div
            role="separator"
            aria-orientation="horizontal"
            aria-label={t("terminal:height")}
            aria-valuenow={height}
            aria-valuemin={MIN_HEIGHT}
            aria-valuemax={clampHeight(Infinity)}
            tabIndex={0}
            onPointerDown={onDrag}
            onKeyDown={onKey}
            onDoubleClick={() => setHeight(preferenceDefaults["terminal.dockHeight"])}
            className="absolute inset-x-0 -top-1 z-10 h-2 cursor-row-resize touch-none hover:bg-ring/40 focus-visible:bg-ring/60 focus-visible:outline-none"
        />
    );
}

// EmptyDock is the dock without terminals: one row, and once open the offer
// to start one.
function EmptyDock({
    host,
    why,
    open,
    toggle,
}: {
    host: Host | undefined;
    // Why the host takes no terminal.
    why: string | undefined;
    open: boolean;
    toggle: () => void;
}) {
    const t = useT();
    const blocked = !open && !!why;
    const Arrow = open ? ChevronDown : ChevronUp;
    return (
        <>
            <Button
                variant="ghost"
                aria-expanded={open}
                disabled={blocked}
                onClick={toggle}
                title="Ctrl+`" // i18n-ignore: keys
                className="h-9 w-full shrink-0 justify-start rounded-none px-4 font-normal text-text-secondary hover:bg-transparent has-[>svg]:px-4 md:px-8 md:has-[>svg]:px-8"
            >
                <TerminalSquare className="size-3.5!" />
                {t("terminal:terminal")}
                <span className="text-xs text-text-muted">
                    {blocked ? t("terminal:blocked") : t("terminal:noSessions")}
                </span>
                <Arrow className="ml-auto" />
            </Button>
            {open && (
                <div className="flex min-h-0 flex-1 flex-col justify-center overflow-auto border-t border-border bg-main">
                    <StateView
                        state="empty"
                        title={t("terminal:empty.title")}
                        description={
                            why ??
                            (host
                                ? t("terminal:empty.host", { host: hostName(host) })
                                : t("terminal:empty.noHost"))
                        }
                        action={<NewTerminalButton labelled />}
                    />
                </div>
            )}
        </>
    );
}

function DockControls({ open, maximized, toggle }: { open: boolean; maximized: boolean; toggle: () => void }) {
    const t = useT();
    const setMaximized = useTerminals((s) => s.setMaximized);
    const Size = maximized ? Minimize2 : Maximize2;
    const Arrow = open ? ChevronDown : ChevronUp;
    return (
        <>
            <Button
                variant="ghost"
                size="icon-xs"
                className="size-7 text-text-secondary"
                aria-label={maximized ? t("terminal:restoreLong") : t("terminal:maximizeLong")}
                title={maximized ? t("terminal:restore") : t("terminal:maximize")}
                onClick={() => setMaximized(!maximized)}
            >
                <Size className="size-3.5!" />
            </Button>
            <Button
                variant="ghost"
                size="icon-xs"
                className="size-7 text-text-secondary"
                aria-expanded={open}
                aria-label={open ? t("terminal:collapseLong") : t("terminal:expandLong")}
                title={open ? t("terminal:collapse") : t("terminal:expand")}
                onClick={toggle}
            >
                <Arrow className="size-4!" />
            </Button>
        </>
    );
}

// useDockToggle opens and closes the dock, also with Ctrl+` from anywhere.
// Closing it from inside gives the keyboard back to where it was.
function useDockToggle(dock: React.RefObject<HTMLElement | null>) {
    const cameFrom = useRef<HTMLElement | null>(null);
    const toggle = useCallback(() => {
        const { open, setOpen } = useTerminals.getState();
        const inside = dock.current?.contains(document.activeElement);
        if (!open) cameFrom.current = lastUsed(dock.current);
        setOpen(!open);
        if (open && inside) focusOr(cameFrom.current);
    }, [dock]);
    useEffect(() => {
        // Before xterm sees the key.
        const onKey = (e: KeyboardEvent) => {
            if (!isDockKey(e)) return;
            e.preventDefault();
            e.stopPropagation();
            if (!e.repeat) toggle();
        };
        window.addEventListener("keydown", onKey, { capture: true });
        return () => window.removeEventListener("keydown", onKey, { capture: true });
    }, [toggle]);
    return toggle;
}

function DockTabs({
    shells,
    activeID,
    open,
    children,
}: {
    shells: readonly ShellEntry[];
    activeID: string | null;
    open: boolean;
    children: React.ReactNode;
}) {
    const t = useT();
    const { focus, activate, closeShell, setStartedShell } = useTerminals();
    const [closing, setClosing] = useState<ShellEntry | null>(null);
    const active = shells.find((s) => s.id === activeID);
    return (
        <Tabs
            value={activeID ?? ""}
            onValueChange={activate}
            // The arrow keys move along the tabs without taking the keyboard
            // into each terminal on the way.
            activationMode="manual"
            className="min-h-0 flex-1 gap-0"
        >
            <div className="flex h-9 shrink-0 items-center gap-1 px-2 md:px-6">
                <TabsList aria-label={t("terminal:terminals")} className="h-9 min-w-0 gap-0 rounded-none border-0 p-0">
                    {shells.map((s) => (
                        <span key={s.id} role="presentation" className="flex h-full shrink-0 items-center border-b-2 border-transparent pr-1 has-data-[state=active]:border-text-primary">
                            <TabsTrigger
                                value={s.id}
                                onClick={() => activate(s.id)}
                                className="rounded-none px-2 data-[state=active]:bg-transparent"
                            >
                                {s.container ? <Container /> : <TerminalSquare />}
                                {s.label}
                                {s.startedShell && (
                                    <span
                                        data-testid="terminal-started-shell"
                                        title={t("terminal:startedShell", { shell: s.startedShell, asked: s.shell || t("terminal:hostDefault") })}
                                        className="font-mono text-xs text-text-secondary"
                                    >
                                        {shellName(s.startedShell)}
                                    </span>
                                )}
                            </TabsTrigger>
                            <Button
                                variant="ghost"
                                size="icon-xs"
                                aria-label={t("terminal:closeOne", { name: s.label })}
                                className="text-text-secondary"
                                onClick={() => (s.startedShell ? setClosing(s) : closeShell(s.id))}
                            >
                                <X className="size-3.5!" />
                            </Button>
                        </span>
                    ))}
                </TabsList>
                <NewTerminalButton active={active} />
                <span className="ml-auto truncate pr-1 text-xs text-text-secondary max-md:hidden">
                    {active && <RecordingNote key={active.id} shell={active} />}
                </span>
                {children}
            </div>
            <div className={cn("relative min-h-0 flex-1 border-t border-border bg-main", !open && "hidden")}>
                {shells.map((s) => (
                    <TabsContent
                        key={s.id}
                        value={s.id}
                        // Every terminal stays mounted: unmounting closes its
                        // connection and ends what runs in it.
                        forceMount
                        tabIndex={-1}
                        className="absolute inset-0 px-4 py-3 data-[state=inactive]:hidden md:px-8"
                    >
                        <Suspense fallback={<StateView state="loading" what={t("terminal:theTerminal")} />}>
                            <Terminal
                                shellId={s.id}
                                projectID={s.projectID}
                                sessionHash={s.host.agent_id ?? ""}
                                shell={s.shell}
                                container={s.container?.id}
                                focus={open && s.id === activeID ? focus : 0}
                                onShellStarted={(shell) => setStartedShell(s.id, shell)}
                                onClose={(reason) => {
                                    // The tab closes with the session, taking the
                                    // terminal's last line with it; a toast says
                                    // why when nobody asked for it.
                                    reportTerminalEnd(reason, s);
                                    closeShell(s.id);
                                }}
                            />
                        </Suspense>
                    </TabsContent>
                ))}
            </div>
            <ConfirmDialog
                open={closing !== null}
                onOpenChange={(o) => !o && setClosing(null)}
                title={t("terminal:close.title", { name: closing?.label ?? "" })}
                description={t("terminal:close.description")}
                confirmLabel={t("terminal:close.confirm")}
                destructive
                onConfirm={() => closing && closeShell(closing.id)}
            />
        </Tabs>
    );
}

// What the server said as the shell opened: turning recording on or off later
// does not change this session. An older server is asked for the setting.
function RecordingNote({ shell }: { shell: ShellEntry }) {
    const t = useT();
    const { data } = useQuery({
        queryKey: qk.recordingPolicy(shell.projectID, shell.id),
        queryFn: () => listRecordings(shell.projectID, { limit: 1 }),
        staleTime: Infinity,
        meta: NOT_OF_PAGE,
        enabled: shell.startedShell !== undefined && shell.recording === undefined,
    });
    if (shell.recording === "failed") return <span className="text-warning">{t("terminal:recordingFailed")}</span>;
    if (shell.recording) return shell.recording === "on" ? t("terminal:recorded") : t("terminal:notRecorded");
    if (data?.recording_enabled === undefined) return null;
    return data.recording_enabled ? t("terminal:recorded") : t("terminal:notRecorded");
}
