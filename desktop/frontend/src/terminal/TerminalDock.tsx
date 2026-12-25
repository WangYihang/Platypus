import { ChevronDown, ChevronUp, TerminalSquare } from "lucide-react";
import {
    type KeyboardEvent as ReactKeyboardEvent,
    Suspense,
    useCallback,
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
import { preferenceDefaults, usePreference } from "@/lib/preferences";
import { focusOr, lastUsed } from "@/lib/returnFocus";
import { keyLabel, useShortcuts } from "@/lib/shortcuts";
import { useAccess } from "@/lib/useAccess";
import { useSeamDrag } from "@/lib/useSeamDrag";
import { useT, withTexts } from "@/i18n";

import { useTerminals, whyNoTerminal } from "./terminals";

// Most visits open no terminal, and see only the bar.
const loadTabs = withTexts(() => import("./DockTabs"), "drop", "share", "terminal");
const DockTabs = lazyPart(loadTabs);
const loadOpen = withTexts(() => import("./OpenTerminal"), "drop", "terminal", "transfers");
const loadTerminal = () => Promise.all([loadTabs(), loadOpen()]);
const DockOffer = lazyPart(withTexts(() => import("./DockOffer"), "terminal"));

// Below this an open terminal has fewer rows than the shell is told (see
// MIN_TERM_ROWS in pages/Terminal).
const MIN_HEIGHT = 230;
const KEY_STEP = 24;
const clampHeight = (h: number) => Math.round(Math.max(MIN_HEIGHT, Math.min(window.innerHeight * 0.8, h)));

// TerminalDock is the bar at the bottom with the open terminals. It sits
// beside the page, not in it, so a shell outlives navigation; collapsing
// it hides the terminals and keeps them running. Opening it starts no
// shell. On a page without a host it shows only while it has something.
export default function TerminalDock() {
    const t = useT();
    const { shells, open, maximized, closeAll } = useTerminals();
    const { project } = useShell();
    const { host } = useRouteHost();
    const access = useAccess(project?.id);
    const [height, setHeight] = usePreference("terminal.dockHeight");
    const dock = useRef<HTMLElement>(null);
    const { toggle, onFocus } = useDockToggle(dock);

    // Without the dock there are no connections: signed out, say.
    useEffect(() => closeAll, [closeAll]);

    const offered = host && access.can("hosts:exec") && host.approval_status !== "pending";
    if (!open && shells.length === 0 && !offered) return null;
    const empty = shells.length === 0;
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
            {empty ? (
                <EmptyDock host={host} why={why} open={open} toggle={toggle} />
            ) : (
                <Suspense fallback={<StateView state="loading" what={t("layout:terminal.title")} />}>
                    <DockTabs toggle={toggle} />
                </Suspense>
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
    const blocked = !open && !!why;
    const Arrow = open ? ChevronDown : ChevronUp;
    return (
        <>
            {host && !why && <LoadLater load={loadTerminal} />}
            <Button
                variant="ghost"
                aria-expanded={open}
                disabled={blocked}
                onClick={toggle}
                title={keyLabel("general.terminal")}
                className="h-9 w-full shrink-0 justify-start rounded-none px-4 font-normal text-text-secondary hover:bg-transparent has-[>svg]:px-4 md:px-8 md:has-[>svg]:px-8"
            >
                <TerminalSquare className="size-3.5!" />
                {t("layout:terminal.title")}
                <span className="text-xs text-text-muted">
                    {blocked ? t("layout:terminal.blocked") : t("layout:terminal.noSessions")}
                </span>
                <Arrow className="ml-auto" />
            </Button>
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
// Closing it from inside gives the keyboard back to where it was.
function useDockToggle(dock: React.RefObject<HTMLElement | null>) {
    const cameFrom = useRef<HTMLElement | null>(null);
    const toggle = useCallback(() => {
        const { open, setOpen } = useTerminals.getState();
        const inside = dock.current?.contains(document.activeElement);
        setOpen(!open);
        if (open && inside) focusOr(cameFrom.current);
    }, [dock]);
    useShortcuts({ "general.terminal": (e) => e.repeat || toggle() });
    const onFocus = ({ relatedTarget }: React.FocusEvent) => {
        if (!dock.current?.contains(relatedTarget)) cameFrom.current = lastUsed(dock.current);
    };
    return { toggle, onFocus };
}
