import { useEffect, useRef, useState } from "react";
import { toast } from "sonner";

import { humanizeError } from "@/lib/humanizeError";
import { t } from "@/i18n";

/** From then on a dialog offers to go on without it. */
export const OFFER_AFTER_MS = 2_000;

/** Whether the user still waits in the dialog. Who left it is somewhere else by now:
 *  then close nothing and go nowhere. */
export type StillHere = () => boolean;

/** What an action returns that has told the end itself, after it was left. */
export const TOLD = Symbol("told");

const running = new Set<object>();
/** Whether a dialog waits for its action. */
export const actionRuns = () => running.size > 0;

interface Leaving {
    /** What the messages call the action. */
    what: string;
    /** What it is done to. */
    about?: string;
    close: () => void;
    /** Called as well when the dialog is left while it is busy. */
    onLeave?: () => void;
    /** The dialog cannot be left, as its answer is shown on the page only once. */
    stays?: boolean;
}

/** useAction runs what a dialog was opened for. The dialog waits for it, and after a
 *  moment can be left: then the end comes as a message. */
export function useAction({ what: title, about, close, onLeave, stays = false }: Leaving) {
    // "Delete old?" is no question any more.
    const action = title.replace(/\s*[?？]$/, "");
    const what = about ? t("common:background.of", { action, about }) : action;
    const [busy, setBusy] = useState(false);
    const [slow, setSlow] = useState(false);
    const [error, setError] = useState<unknown>(null);
    const current = useRef<{ message?: string | number } | undefined>(undefined);
    const mounted = useRef(false);
    useEffect(() => {
        mounted.current = true;
        return () => {
            mounted.current = false;
            if (current.current) running.delete(current.current);
        };
    }, []);

    async function run(action: (here: StillHere) => unknown, then?: () => void) {
        const own: { message?: string | number } = {};
        current.current = own;
        running.add(own);
        const here = () => current.current === own;
        setBusy(true);
        setError(null);
        const timer = setTimeout(() => here() && setSlow(true), OFFER_AFTER_MS);
        try {
            const end = await action(here);
            if (here()) then?.();
            else if (end === TOLD) toast.dismiss(own.message);
            else toast.success(t("common:background.done", { what }), { id: own.message });
        } catch (e) {
            if (here() && mounted.current) setError(e);
            else {
                // It stays until it is closed: nobody was looking.
                toast.error(t("common:background.failed", { what }), { id: own.message, description: humanizeError(e), duration: Infinity });
            }
        } finally {
            clearTimeout(timer);
            if (here()) reset();
        }
    }

    function reset() {
        if (current.current) running.delete(current.current);
        current.current = undefined;
        setBusy(false);
        setSlow(false);
    }

    const mayLeave = !busy || (slow && !stays);

    /** Closes the dialog, unless it has to wait. */
    function leave() {
        if (!mayLeave) return;
        if (busy) {
            current.current!.message = toast.loading(t("common:background.running", { what }));
            onLeave?.();
        }
        reset();
        setError(null);
        close();
    }

    return { busy, error, run, leave, mayLeave, goesOn: busy && mayLeave };
}
