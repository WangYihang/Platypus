import { useEffect, useRef } from "react";
import { createPath, useBlocker } from "react-router-dom";

import ConfirmDialog from "@/components/ConfirmDialog";
import { useT } from "@/i18n";

/** For the navigation of the page itself after it has saved. */
export const SAVED = { state: { saved: true } };

// LeaveGuard asks before the page is left and something is lost with it.
export default function LeaveGuard({ changed, secret = false }: { changed: boolean; secret?: boolean }) {
    const losing = changed || secret;
    const t = useT();
    // The dialog closes itself after Leave. Back comes a moment later and
    // would ask again if that were a Cancel.
    const leaving = useRef(false);
    // Back goes to an old entry, whose state says nothing about now.
    const blocker = useBlocker(
        ({ currentLocation, nextLocation, historyAction }) =>
            losing &&
            // As when something opens over the page: it stays.
            createPath(currentLocation) !== createPath(nextLocation) &&
            (historyAction === "POP" || !(nextLocation.state as { saved?: boolean } | null)?.saved),
    );
    useEffect(() => {
        if (blocker.state === "blocked") leaving.current = false;
    }, [blocker.state]);
    useEffect(() => {
        if (!losing) return;
        const ask = (e: BeforeUnloadEvent) => e.preventDefault();
        window.addEventListener("beforeunload", ask);
        return () => window.removeEventListener("beforeunload", ask);
    }, [losing]);
    return (
        <ConfirmDialog
            open={blocker.state === "blocked"}
            onOpenChange={(open) => !open && !leaving.current && blocker.reset?.()}
            title={t("access:leave.title")}
            description={secret ? t("access:leave.secret") : t("access:leave.changes")}
            confirmLabel={t("access:leave.confirm")}
            destructive
            onConfirm={() => {
                leaving.current = true;
                blocker.proceed?.();
            }}
        />
    );
}
