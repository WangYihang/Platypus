// RedactionNotice says how the server redacted what an inventory page
// shows (#460). The server decides; this only explains it.


import type { InventoryPolicyMode, InventoryRedaction } from "../../../../lib/api";
import { Alert } from "@/components/ui/alert";

export function RedactionNotice({
    redaction,
    policyMode,
    masked,
    hidden = "Values are hidden, only the variable names are shown",
}: {
    redaction?: InventoryRedaction;
    policyMode?: InventoryPolicyMode;
    masked?: number;
    // What the caller does not see without inventory:secrets.
    hidden?: string;
}) {
    let text: string | null = null;
    if (redaction === "all") {
        text = `${hidden}: your project role lacks inventory:secrets. Ask a project admin for access.`;
    } else if (redaction === "policy") {
        text = `This host's inventory policy masks secrets${masked ? ` (${masked} masked)` : ""}. Masked values read [redacted].`;
    }
    const disabled = policyMode === "disabled";
    if (!text && !disabled) return null;
    return (
        <Alert>
            {text}
            {disabled && (
                <div>
                    Collection is disabled by this host&apos;s inventory policy; the data shown is from the
                    last collection.
                </div>
            )}
        </Alert>
    );
}
