// RedactionNotice says how the server redacted what an inventory page
// shows (#460). The server decides; this only explains it.


import type { InventoryPolicyMode, InventoryRedaction } from "../../../../lib/api";
import { Alert } from "@/components/ui/alert";
import { useT } from "@/i18n";

export function RedactionNotice({
    redaction,
    policyMode,
    masked,
    hidden,
}: {
    redaction?: InventoryRedaction;
    policyMode?: InventoryPolicyMode;
    masked?: number;
    // What the caller does not see without inventory:secrets.
    hidden?: string;
}) {
    const t = useT();
    let text: string | null = null;
    if (redaction === "all") {
        text = t("system:shared.redaction.all", { hidden: hidden ?? t("system:shared.redaction.values") });
    } else if (redaction === "policy") {
        text = masked ? t("system:shared.redaction.policyCount", { n: masked }) : t("system:shared.redaction.policy");
    }
    const disabled = policyMode === "disabled";
    if (!text && !disabled) return null;
    return (
        <Alert>
            {text}
            {disabled && (
                <div>{t("system:shared.redaction.disabled")}</div>
            )}
        </Alert>
    );
}
