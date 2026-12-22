import { toast } from "sonner";

import { humanizeError } from "./humanizeError";

// copyText copies to the clipboard and says so. It fails without a secure
// context, and then the user needs to know.
export async function copyText(text: string, successMessage = "Copied to clipboard"): Promise<void> {
    try {
        await navigator.clipboard.writeText(text);
        toast.success(successMessage);
    } catch (e) {
        toast.error(`Couldn't copy: ${humanizeError(e)}`);
    }
}
