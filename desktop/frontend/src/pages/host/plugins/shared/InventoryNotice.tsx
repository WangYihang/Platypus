// Notices shared by the host inventory tabs (Environment, History):
// how the server redacted what is shown, and why a tab is refused
// (#460). The server decides both; these only explain them.

import { ShieldAlert } from "lucide-react";

import EmptyState from "../../../../components/EmptyState";
import Mono from "../../../../components/Mono";
import { font, palette, radius, space } from "../../../../layout/theme";
import type { InventoryPolicyMode, InventoryRedaction } from "../../../../lib/api";

export function RedactionNotice({
    redaction,
    policyMode,
    masked,
}: {
    redaction?: InventoryRedaction;
    policyMode?: InventoryPolicyMode;
    masked?: number;
}) {
    let text: string | null = null;
    if (redaction === "all") {
        text =
            "Values are hidden: your project role lacks inventory:secrets. Variable names are shown; ask a project admin for access to see values.";
    } else if (redaction === "policy") {
        text = `This host's inventory policy masks secrets${masked ? ` (${masked} masked)` : ""}. Masked values read [redacted].`;
    }
    const disabled = policyMode === "disabled";
    if (!text && !disabled) return null;
    return (
        <div
            role="note"
            style={{
                display: "flex",
                flexDirection: "column",
                gap: space[1],
                padding: `${space[2]} ${space[3]}`,
                border: `1px solid ${palette.border}`,
                borderRadius: radius.md,
                color: palette.textSecondary,
                fontSize: font.size.xs,
            }}
        >
            {text && <span>{text}</span>}
            {disabled && (
                <span>
                    Collection is disabled by this host&apos;s inventory policy; the data
                    shown is from the last collection.
                </span>
            )}
        </div>
    );
}

export function InventoryAccessDenied({ what, permission }: { what: string; permission: string }) {
    return (
        <EmptyState
            icon={<ShieldAlert />}
            title={`You cannot view this host's ${what}`}
            description={
                <span>
                    Your project role lacks the <Mono>{permission}</Mono> permission. A project
                    admin can grant it by changing your role.
                </span>
            }
        />
    );
}
