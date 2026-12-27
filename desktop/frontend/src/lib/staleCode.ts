// After an update of the server the code an open page has not loaded yet is
// gone, since its files carry other names. The page then has to be loaded
// again; that happens by itself unless something would be lost by it
// (components/lazyPart), and the new page says why.

import { WAIT, fetchWithin } from "./answer";
import { toast } from "sonner";

import { listWords } from "./listWords";
import { wait } from "./retryWait";
import { isUploading } from "./upload-senders";
import { t } from "@/i18n";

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

const TRY_AGAIN_AFTER_MS = 1_500;

/** Loads code, and tries once more after a moment: the network may only
 *  have failed for a short time. */
export async function loadCode<T>(load: () => Promise<T>): Promise<T> {
    try {
        return await load();
    } catch (e) {
        if (!mayComeBack(e)) throw e;
        await wait(TRY_AGAIN_AFTER_MS);
        return load();
    }
}

/** Whether asking again can help. Vite asks for a style only once, and
 *  would then show the part without it. */
export const mayComeBack = (error: unknown) => isMissingCode(error) && !/CSS/.test((error as Error).message);

let downloads = 0;

/** Counts a download that this page writes itself until it has ended. */
export async function whileDownloading<T>(work: () => Promise<T>): Promise<T> {
    downloads++;
    try {
        return await work();
    } finally {
        downloads--;
    }
}

/** What loading the page again would do to the user's work, as the end of
 *  "Reloading …"; nothing if it is safe. */
export function reloadWould(terminals: number): string | undefined {
    const what = [
        terminals > 0 && t("common:reload.closesTerminals", { count: terminals }),
        (isUploading() || downloads > 0) && t("common:reload.stopsTransfers"),
        // Whoever has unsaved changes asks before the page is left.
        !isUploading() &&
            !window.dispatchEvent(new Event("beforeunload", { cancelable: true })) &&
            t("common:reload.losesChanges"),
    ].filter((w) => w !== false);
    return what.length > 0 ? listWords(what) : undefined;
}

/** Whether the server answers at all. Without it a reload would only
 *  replace the page with the browser's error. */
export const serverAnswers = () =>
    fetchWithin("/", { method: "HEAD", cache: "no-store", waitMs: WAIT.ping }, () => {}).then(
        () => true,
        () => false,
    );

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
    setTimeout(() => toast.info(t("common:reload.done")));
}
