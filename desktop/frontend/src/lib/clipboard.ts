import { toast } from "sonner";

import { humanizeError } from "./humanizeError";
import { t } from "@/i18n";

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
