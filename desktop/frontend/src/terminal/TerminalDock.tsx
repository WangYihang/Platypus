import { ChevronDown, ChevronUp } from "lucide-react";
import {
    type KeyboardEvent as ReactKeyboardEvent,
    Suspense,
    useEffect,
    useRef,
} from "react";

import LoadLater from "@/components/LoadLater";
import StateView from "@/components/StateView";
import { lazyPart } from "@/components/lazyPart";
import { Button } from "@/components/ui/button";
import { useShell } from "@/layout/ProjectShell";
import { useRouteHost } from "@/layout/useRouteHost";
import type { Host } from "@/lib/api";
import { cn } from "@/lib/cn";
import { useKeyboardRoom } from "@/lib/keyboardRoom";
import type { Access } from "@/lib/permissions";
import { preferenceDefaults, usePreference } from "@/lib/preferences";
import { focusOr, lastUsed } from "@/lib/returnFocus";
import { keyLabel, useShortcuts } from "@/lib/shortcuts";
import { useAccess } from "@/lib/useAccess";
import { useSeamDrag } from "@/lib/useSeamDrag";
import { useT, withTexts } from "@/i18n";

import PanelTabs, { PanelDivider, showPart, useDockParts } from "./PanelTabs";
import { type DockPart, logHost, useTerminals, whyNoTerminal } from "./terminals";
import { useKept } from "./useKept";

// Most visits open no terminal, and see only the bar.
const loadTabs = withTexts(() => import("./DockTabs"), "drop", "share", "terminal");
const DockTabs = lazyPart(loadTabs);
const loadOpen = withTexts(() => import("./OpenTerminal"), "drop", "terminal", "transfers");
const loadTerminal = () => Promise.all([loadTabs(), loadOpen()]);
const DockOffer = lazyPart(withTexts(() => import("./DockOffer"), "terminal"));
const LogPart = lazyPart(withTexts(() => import("./log/LogPart"), "hostLog", "logs", "plugins", "prepare", "terminal"));

// Below this an open terminal has fewer rows than the shell is told (see
// MIN_TERM_ROWS in pages/Terminal).
const MIN_HEIGHT = 230;
const KEY_STEP = 24;
const clampHeight = (h: number) => Math.round(Math.max(MIN_HEIGHT, Math.min(window.innerHeight * 0.8, h)));

// TerminalDock is the bar at the bottom with the open terminals and the logs
// of hosts. It sits beside the page, not in it, so a shell outlives navigation;
// collapsing it hides the terminals and keeps them running. Opening it starts
// no shell. The log follows the page from host to host.
export default function TerminalDock() {
    const t = useT();
    const { shells, open, maximized: large, log, seeHost, closeAll } = useTerminals();
    const typing = useKeyboardRoom() !== undefined;
    const maximized = large || typing;
    const { project } = useShell();
    const { host } = useRouteHost();
    const access = useAccess(project?.id);
    const parts = useDockParts();
    const [height, setHeight] = usePreference("terminal.dockHeight");
    const dock = useRef<HTMLElement>(null);
    const { toggle, onFocus } = useDockToggle(dock, parts);
    useKept(access.can("hosts:exec"));

    // Without the dock there are no connections: signed out, say. The shells go on.
    useEffect(() => closeAll, [closeAll]);

    useEffect(() => {
        if (host) seeHost(logHost(host));
    }, [host, seeHost]);

    if (!open && shells.length === 0 && !offers(host, access, !!log.host)) return null;
    const why = host && whyNoTerminal(host, access);

    return (
        <section
            ref={dock}
            aria-label={t("layout:terminal.title")}
            data-testid="terminal-dock"
            data-open={open}
            onFocus={onFocus}
            className={cn("relative flex shrink-0 flex-col border-t border-border bg-rail", maximized && "min-h-0 flex-1")}
            style={open && !maximized ? { height, maxHeight: "80%" } : undefined}
        >
            {open && !maximized && <DockSeam dock={dock} height={height} setHeight={setHeight} />}
            {shells.length > 0 && (
                <Suspense fallback={<StateView state="loading" what={t("layout:terminal.title")} />}>
                    <DockTabs toggle={toggle} />
                </Suspense>
            )}
            <UnderTheTabs shells={shells.length} toggle={toggle} host={host} why={why} />
        </section>
    );
}

// offers says whether there is something to open: on the page of a host, and
// after that the log of the host on every page.
const offers = (host: Host | undefined, { can }: Access, seen: boolean) =>
    host ? host.approval_status !== "pending" && can("hosts:exec", "plugins:read", "hosts:logs") : seen && can("plugins:read", "hosts:logs");

// UnderTheTabs is what the dock shows in the place of the terminals: a log, or
// that there are none.
function UnderTheTabs({ shells, toggle, host, why }: { shells: number; toggle: () => void; host: Host | undefined; why: string | undefined }) {
    const t = useT();
    const { open, part } = useTerminals();
    if (open && part === "log") {
        return (
            <Suspense fallback={<StateView state="loading" what={t("layout:dock.log")} />}>
                <LogPart toggle={toggle} />
            </Suspense>
        );
    }
    return shells === 0 && <EmptyDock host={host} why={why} open={open} toggle={toggle} />;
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
            aria-label={t("layout:terminal.height")}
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
    const canOpen = useDockParts().includes("terminal");
    const blocked = !open && canOpen && !!why;
    const Arrow = open ? ChevronDown : ChevronUp;
    return (
        <>
            {host && !why && <LoadLater load={loadTerminal} />}
            <div className="flex h-9 shrink-0 items-center gap-1 px-2 md:px-6">
                <PanelTabs />
                <PanelDivider />
                <Button
                    variant="ghost"
                    aria-expanded={open}
                    aria-label={t(open ? "layout:dock.collapse" : "layout:dock.expand")}
                    disabled={blocked}
                    onClick={toggle}
                    title={keyLabel("general.terminal")}
                    className="h-full min-w-0 flex-1 justify-start rounded-none px-1 text-xs font-normal text-text-muted hover:bg-transparent has-[>svg]:px-1"
                >
                    {blocked ? (host?.look_only ? why : t("layout:terminal.blocked")) : canOpen && t("layout:terminal.noSessions")}
                    <Arrow className="ml-auto text-text-secondary" />
                </Button>
            </div>
            {open && (
                <div className="flex min-h-0 flex-1 flex-col justify-center overflow-auto border-t border-border bg-main">
                    <Suspense fallback={<StateView state="loading" />}>
                        <DockOffer host={host} why={why} />
                    </Suspense>
                </div>
            )}
        </>
    );
}

// useDockToggle opens and closes the dock, also by its shortcut from anywhere.
// Closing it from inside gives the keyboard back to where it was. The shortcut
// is that of the terminals: from the log it leads to them.
function useDockToggle(dock: React.RefObject<HTMLElement | null>, parts: readonly DockPart[]) {
    const cameFrom = useRef<HTMLElement | null>(null);
    const act = (byKey: boolean) => {
        const { open, part, setOpen } = useTerminals.getState();
        const next = parts.includes("terminal") && (byKey || part === "terminal") ? "terminal" : "log";
        if (part !== next && (byKey || !open)) return showPart(next);
        const inside = dock.current?.contains(document.activeElement);
        setOpen(!open);
        if (open && inside) focusOr(cameFrom.current);
    };
    useShortcuts({ "general.terminal": (e) => e.repeat || act(true) });
    const onFocus = ({ relatedTarget }: React.FocusEvent) => {
        if (!dock.current?.contains(relatedTarget)) cameFrom.current = lastUsed(dock.current);
    };
    return { toggle: () => act(false), onFocus };
}
