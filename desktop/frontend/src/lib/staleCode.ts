// After an update of the server the code an open page has not loaded yet is
// gone, since its files carry other names. The page then has to be loaded
// again; that happens by itself, and the new page says why.

import { toast } from "sonner";

const KEY = "platypus.reloaded_for_code";
// A second failure this soon means that loading again does not help.
const AGAIN_AFTER_MS = 60_000;

/** Whether an error is the browser's for a module or style it could not
 *  load: Chromium, Firefox, Safari, and Vite for a style. */
export function isMissingCode(error: unknown): boolean {
    return (
        error instanceof Error &&
        /dynamically imported module|Importing a module script failed|Unable to preload CSS/i.test(error.message)
    );
}

interface Reloaded {
    at: number;
    told?: boolean;
}

const last = (): Reloaded => JSON.parse(sessionStorage.getItem(KEY) ?? '{"at":0}') as Reloaded;
const remember = (r: Reloaded) => sessionStorage.setItem(KEY, JSON.stringify(r));

export const canReload = () => Date.now() - last().at > AGAIN_AFTER_MS;

export function reloadForCode() {
    remember({ at: Date.now() });
    window.location.reload();
}

/** sayReloaded tells, once, that the page was loaded again by itself. */
export function sayReloaded() {
    const r = last();
    if (!r.at || r.told) return;
    remember({ ...r, told: true });
    // After the first render: the toaster has to be there.
    setTimeout(() => toast.info("The page was loaded again: part of it was missing, most likely after a server update."));
}
