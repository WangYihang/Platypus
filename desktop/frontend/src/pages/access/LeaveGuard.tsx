import { useEffect } from "react";
import { useBlocker } from "react-router-dom";

import ConfirmDialog from "@/components/ConfirmDialog";
import { useT } from "@/i18n";

/** For the navigation of the page itself after it has saved. */
export const SAVED = { state: { saved: true } };

// LeaveGuard asks before the page is left and something is lost with it.
export default function LeaveGuard({ changed, secret = false }: { changed: boolean; secret?: boolean }) {
    const losing = changed || secret;
    const t = useT();
    // Back goes to an old entry, whose state says nothing about now.
    const blocker = useBlocker(
        ({ nextLocation, historyAction }) =>
            losing && (historyAction === "POP" || !(nextLocation.state as { saved?: boolean } | null)?.saved),
    );
    useEffect(() => {
        if (!losing) return;
        const ask = (e: BeforeUnloadEvent) => e.preventDefault();
        window.addEventListener("beforeunload", ask);
        return () => window.removeEventListener("beforeunload", ask);
    }, [losing]);
    return (
        <ConfirmDialog
            open={blocker.state === "blocked"}
            onOpenChange={(open) => !open && blocker.state === "blocked" && blocker.reset()}
            title={t("access:leave.title")}
            description={secret ? t("access:leave.secret") : t("access:leave.changes")}
            confirmLabel={t("access:leave.confirm")}
            destructive
            onConfirm={() => blocker.proceed?.()}
        />
    );
}
