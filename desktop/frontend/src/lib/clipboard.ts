import { toast } from "sonner";

import { humanizeError } from "./humanizeError";
import { t } from "@/i18n";

/** Whether the browser lets the page write to the clipboard at all: only over HTTPS. */
export const canCopy = () => window.isSecureContext;

// copyText copies to the clipboard and says so. It fails without a secure
// context, and then the user needs to know.
export async function copyText(text: string, successMessage = t("common:copy.done")): Promise<void> {
    try {
        await navigator.clipboard.writeText(text);
        toast.success(successMessage);
    } catch (e) {
        toast.error(t("common:copy.failed", { error: humanizeError(e) }));
    }
}

// writeText copies without a word, for what happens by itself. A browser may
// refuse it, for example without focus.
export async function writeText(text: string): Promise<void> {
    await navigator.clipboard?.writeText(text).catch(() => {});
}

// readText may ask the user first, and fails if they do not allow it.
export function readText(): Promise<string> {
    return navigator.clipboard.readText();
}
