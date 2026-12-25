import { useRef } from "react";

import { font, palette, space } from "@/layout/theme";
import { focusOr, lastUsed } from "@/lib/returnFocus";
import { pressed, useShortcuts } from "@/lib/shortcuts";
import { t } from "@/i18n";

import TransferRow from "./TransferRow";
import { useTransfersDrawer } from "./TransfersDrawer";
import { Button } from "./ui/button";

// TransfersPanel is a right-anchored side panel that lists every
// transfer in the active workspace. It's a persistent surface in the
// shell — the operator opens it once, leaves it open, and watches
// progress while they continue working. Designed to slide over the
// outlet rather than push it: pushing would reflow every page on
// drawer open.
export default function TransfersPanel() {
    const { setOpen, rows } = useTransfersDrawer();
    const drawer = useRef<HTMLDivElement>(null);
    const close = () => {
        const inside = drawer.current?.contains(document.activeElement);
        setOpen(false);
        if (inside) focusOr(lastUsed(drawer.current));
    };
    // It lies over the page, which keeps the keyboard.
    useShortcuts({ "general.closeTransfers": close });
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
                    {t("layout:transfers.title")}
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
                    rows.map((it) => <TransferRow key={it.id} item={it} />)
                )}
            </div>
        </div>
    );
}
