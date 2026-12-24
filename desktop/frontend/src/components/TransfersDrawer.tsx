import { ReactNode, Suspense, createContext, useContext, useEffect, useMemo, useRef, useState } from "react";
import { ArrowDownToLine } from "lucide-react";

import { font, palette, space } from "../layout/theme";
import { getSession, onSessionChange } from "../lib/auth";
import { createTransfersStore, type TransferItem } from "../lib/transfers";
import { focusOr, lastUsed } from "@/lib/returnFocus";
import { pressed, useShortcuts } from "@/lib/shortcuts";
import { counted } from "@/lib/nouns";
import { useMoving } from "./TransferControls";
import { TotalPace, TransferPaceProvider } from "./TransferPace";
import { Button } from "./ui/button";
import { lazyPart } from "./lazyPart";
import { t } from "@/i18n";

const TransferRow = lazyPart(() => import("./TransferRow"));

// TransfersDrawerContext is a tiny app-level toggle for the right-side
// transfers drawer, so the Files toolbar and the status bar can both open
// it.
interface TransfersDrawerContextValue {
    // Whether the caller may see transfers.
    allowed: boolean;
    open: boolean;
    setOpen: (v: boolean) => void;
    rows: TransferItem[];
}

const TransfersDrawerContext = createContext<TransfersDrawerContextValue | null>(null);

export function TransfersDrawerProvider({
    projectID,
    allowed = true,
    children,
}: {
    projectID?: string;
    allowed?: boolean;
    children: ReactNode;
}) {
    const [open, setOpen] = useState(false);
    const [rows, setRows] = useState<TransferItem[]>([]);
    const [sessionToken, setSessionToken] = useState<string | null>(
        () => getSession()?.sessionToken ?? null,
    );

    useEffect(() => {
        return onSessionChange(() => {
            setSessionToken(getSession()?.sessionToken ?? null);
        });
    }, []);

    // Re-create the store on login/logout so we don't keep a stale
    // auth header bound. A server admin sees the transfers of every
    // project; the others may only ask for those of the one they are in.
    const everywhere = getSession()?.user.role === "admin";
    const scope = everywhere ? "" : projectID;
    const store = useMemo(
        () => (allowed && sessionToken && scope !== undefined ? createTransfersStore({ projectId: scope || undefined }) : null),
        [allowed, sessionToken, scope],
    );

    useEffect(() => {
        if (!store) {
            // Synchronising with an external transfers store, subscribed to below.
            // oxlint-disable-next-line react/set-state-in-effect
            setRows([]);
            return;
        }
        let cancelled = false;
        store.load().catch(() => {
            // Surface failure quietly — the drawer renders an empty
            // state and the per-host transfers tab repeats the load.
        });
        const unsub = store.subscribe((next) => {
            if (cancelled) return;
            setRows(next);
        });
        return () => {
            cancelled = true;
            unsub();
            store.dispose();
        };
    }, [store]);

    const value = useMemo<TransfersDrawerContextValue>(
        () => ({ allowed, open: open && allowed, setOpen, rows }),
        [allowed, open, rows],
    );
    return (
        <TransfersDrawerContext.Provider value={value}>
            <TransferPaceProvider rows={rows}>{children}</TransferPaceProvider>
        </TransfersDrawerContext.Provider>
    );
}

export function useTransfersDrawer(): TransfersDrawerContextValue {
    const ctx = useContext(TransfersDrawerContext);
    if (!ctx) {
        // Outside the provider (login screens, the projects landing
        // route) the drawer is meaningless. Returning a no-op shape
        // lets the button render conditionally without throwing.
        return { allowed: true, open: false, setOpen: () => {}, rows: [] };
    }
    return ctx;
}

// TransfersButton opens the drawer from the status bar. It counts what
// runs, with its speed.
export function TransfersButton() {
    const { allowed, rows, open, setOpen } = useTransfersDrawer();
    const moving = useMoving(rows);
    const activeCount = moving.length;
    if (!allowed) return null;
    return (
        <Button
            variant="ghost"
            size="xs"
            data-testid="transfers-button"
            aria-expanded={open}
            onClick={() => setOpen(!open)}
            className="font-normal text-text-secondary"
        >
            <ArrowDownToLine className="size-3.5!" />
            {activeCount > 0 ? counted(t, "transfer", activeCount) : t("transfers:title")}
            {activeCount > 0 && (
                // Not part of the button's name, which would change every second.
                <span aria-hidden className="min-w-16 text-right max-md:hidden">
                    <TotalPace rows={moving} />
                </span>
            )}
        </Button>
    );
}

// TransfersDrawer is a right-anchored side panel that lists every
// transfer in the active workspace. It's a persistent surface in the
// shell — the operator opens it once, leaves it open, and watches
// progress while they continue working. Designed to slide over the
// outlet rather than push it: pushing would reflow every page on
// drawer open.
export function TransfersDrawer() {
    const { open, setOpen, rows } = useTransfersDrawer();
    const drawer = useRef<HTMLDivElement>(null);
    const close = () => {
        const inside = drawer.current?.contains(document.activeElement);
        setOpen(false);
        if (inside) focusOr(lastUsed(drawer.current));
    };
    // It lies over the page, which keeps the keyboard.
    useShortcuts({ "general.closeTransfers": open && close });
    if (!open) return null;
    return (
        <div
            ref={drawer}
            onKeyDown={(e) => {
                if (!pressed(e, "general.closeTransfers") || e.defaultPrevented) return;
                e.preventDefault();
                close();
            }}
            data-testid="transfers-drawer"
            role="dialog"
            aria-label={t("transfers:drawer")}
            className="w-105 max-md:w-full"
            style={{
                position: "absolute",
                top: 0,
                right: 0,
                bottom: 0,
                background: palette.surface,
                borderLeft: `1px solid ${palette.border}`,
                display: "flex",
                flexDirection: "column",
                zIndex: 30,
                boxShadow: "var(--shadow-2xl)",
            }}
        >
            <div
                style={{
                    display: "flex",
                    alignItems: "center",
                    justifyContent: "space-between",
                    padding: `${space[3]} ${space[4]}`,
                    borderBottom: `1px solid ${palette.border}`,
                }}
            >
                <span
                    style={{
                        fontSize: font.size.sm,
                        fontWeight: 600,
                        color: palette.textPrimary,
                    }}
                >
                    {t("transfers:title")}
                </span>
                <Button
                    size="sm"
                    variant="ghost"
                    onClick={close}
                    aria-label={t("transfers:closeDrawer")}
                >
                    {t("common:actions.close")}
                </Button>
            </div>
            <div style={{ flex: 1, overflowY: "auto", padding: space[2] }}>
                {rows.length === 0 ? (
                    <div
                        style={{
                            padding: space[6],
                            color: palette.textMuted,
                            fontSize: font.size.xs,
                            textAlign: "center",
                        }}
                    >
                        {t("transfers:drawerEmpty")}
                    </div>
                ) : (
                    <Suspense fallback={null}>
                        {rows.map((it) => (
                            <TransferRow key={it.id} item={it} />
                        ))}
                    </Suspense>
                )}
            </div>
        </div>
    );
}
