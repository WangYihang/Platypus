import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";

import Card from "../../components/Card";
import { palette, space } from "../../layout/theme";
import {
    InventoryPolicy,
    InventoryPolicyMode,
    getInventoryPolicy,
    setInventoryPolicy,
} from "../../lib/api";
import { deniedPermission } from "../../lib/deniedPermission";
import { humanizeError } from "../../lib/humanizeError";

const MODES: Array<{ value: InventoryPolicyMode; label: string; note: string }> = [
    {
        value: "full",
        label: "Full",
        note: "Collect and show values to members whose role holds inventory:secrets.",
    },
    {
        value: "masked",
        label: "Masked",
        note: "Collect, but mask values whose names match the patterns below or that look like secrets (keys, tokens, URL passwords), for everyone.",
    },
    {
        value: "disabled",
        label: "Disabled",
        note: "Stop collecting environment and command history. Data already stored stays readable.",
    },
];

function parsePatterns(text: string): string[] {
    return text
        .split("\n")
        .map((l) => l.trim())
        .filter((l) => l !== "");
}

// InventoryPolicyCard edits the project's host inventory policy
// (#460): whether environment and command history are collected and
// how values are masked. Hosts inherit it unless they set their own.
export default function InventoryPolicyCard({ projectID }: { projectID: string }) {
    const policyQuery = useQuery({
        queryKey: ["inventoryPolicy", projectID],
        queryFn: () => getInventoryPolicy(projectID),
    });
    const policy = policyQuery.data;
    if (policyQuery.error) {
        const perm = deniedPermission(policyQuery.error);
        return (
            <Card header="Host inventory" padding={5}>
                <div style={{ color: palette.textSecondary, fontSize: 12 }}>
                    {perm
                        ? `Your project role lacks ${perm}.`
                        : humanizeError(policyQuery.error)}
                </div>
            </Card>
        );
    }
    // Keyed so a saved or refetched policy resets the form.
    return (
        <PolicyForm
            key={policy ? `${policy.mode}:${policy.updated_at_unix ?? 0}` : "loading"}
            projectID={projectID}
            policy={policy}
        />
    );
}

function PolicyForm({ projectID, policy }: { projectID: string; policy?: InventoryPolicy }) {
    const queryClient = useQueryClient();
    const [mode, setMode] = useState<InventoryPolicyMode>(policy?.mode ?? "full");
    const [patterns, setPatterns] = useState((policy?.redact_patterns ?? []).join("\n"));
    const [saving, setSaving] = useState(false);

    const save = async () => {
        setSaving(true);
        try {
            const next = await setInventoryPolicy(projectID, {
                mode,
                redact_patterns: parsePatterns(patterns),
            });
            queryClient.setQueryData(["inventoryPolicy", projectID], next);
            toast.success("Inventory policy saved");
        } catch (e) {
            const perm = deniedPermission(e);
            toast.error(
                perm
                    ? `Your project role lacks ${perm}`
                    : `Inventory policy: ${humanizeError(e)}`,
            );
        } finally {
            setSaving(false);
        }
    };

    const current = MODES.find((m) => m.value === mode);
    return (
        <Card header="Host inventory" padding={5}>
            <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
                <label
                    style={{
                        display: "flex",
                        alignItems: "center",
                        justifyContent: "space-between",
                        gap: space[4],
                        fontSize: 13,
                        color: palette.textPrimary,
                    }}
                >
                    Collection and redaction
                    <select
                        aria-label="Inventory policy mode"
                        value={mode}
                        disabled={saving || !policy}
                        onChange={(e) => setMode(e.target.value as InventoryPolicyMode)}
                        style={{
                            padding: `${space[1]}px ${space[2]}px`,
                            borderRadius: 4,
                            border: `1px solid ${palette.border}`,
                            background: palette.surface,
                            color: palette.textPrimary,
                            fontSize: 12,
                        }}
                    >
                        {MODES.map((m) => (
                            <option key={m.value} value={m.value}>
                                {m.label}
                            </option>
                        ))}
                    </select>
                </label>
                <div style={{ color: palette.textSecondary, fontSize: 12, lineHeight: 1.5 }}>
                    {current?.note}
                </div>
                {mode === "masked" && (
                    <label style={{ display: "flex", flexDirection: "column", gap: space[1], fontSize: 12 }}>
                        <span style={{ color: palette.textSecondary }}>
                            Variable name patterns to mask, one per line (* and ? wildcards,
                            case-insensitive). Leave empty for the defaults.
                        </span>
                        <textarea
                            aria-label="Redact patterns"
                            value={patterns}
                            disabled={saving}
                            onChange={(e) => setPatterns(e.target.value)}
                            rows={5}
                            placeholder={(policy?.default_redact_patterns ?? []).join("\n")}
                            style={{
                                fontFamily: "monospace",
                                fontSize: 12,
                                padding: space[2],
                                borderRadius: 4,
                                border: `1px solid ${palette.border}`,
                                background: palette.surface,
                                color: palette.textPrimary,
                            }}
                        />
                    </label>
                )}
                <div style={{ display: "flex", justifyContent: "flex-end" }}>
                    <Button type="button" size="sm" onClick={() => void save()} disabled={saving || !policy}>
                        {saving ? "Saving…" : "Save"}
                    </Button>
                </div>
                <div style={{ color: palette.textMuted, fontSize: 11, lineHeight: 1.5 }}>
                    Viewing values needs inventory:secrets, the command history
                    inventory:history and collecting on demand inventory:refresh. Every
                    view, collection and policy change is recorded in the activity log.
                </div>
            </div>
        </Card>
    );
}
