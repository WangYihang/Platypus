import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";

import Card from "../../components/Card";
import { font, palette, radius, space } from "../../layout/theme";
import {
    InventoryKind,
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

// COLLECT_KINDS are the inventory kinds with an automatic collection
// switch, in display order. A new kind adds a row here.
const COLLECT_KINDS: Array<{ kind: InventoryKind; label: string }> = [
    { kind: "environment", label: "Environment" },
    { kind: "command_history", label: "Command history" },
];

type CollectSwitches = Record<InventoryKind, boolean>;

// collectSwitches reads the policy's switches; older servers send
// only collect_env / collect_history, and a kind missing is on.
function collectSwitches(policy?: InventoryPolicy): CollectSwitches {
    const legacy: Partial<CollectSwitches> = {
        environment: policy?.collect_env,
        command_history: policy?.collect_history,
    };
    const out = {} as CollectSwitches;
    for (const { kind } of COLLECT_KINDS) {
        out[kind] = policy?.collect?.[kind] ?? legacy[kind] ?? true;
    }
    return out;
}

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
                <div style={{ color: palette.textSecondary, fontSize: font.size.xs }}>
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

// initialForm is the form state for a loaded (or still loading) policy.
function initialForm(policy?: InventoryPolicy) {
    return {
        mode: policy?.mode ?? "full",
        patterns: (policy?.redact_patterns ?? []).join("\n"),
        collect: collectSwitches(policy),
    };
}

function saveErrorMessage(e: unknown): string {
    const perm = deniedPermission(e);
    return perm ? `Your project role lacks ${perm}` : `Inventory policy: ${humanizeError(e)}`;
}

function PolicyForm({ projectID, policy }: { projectID: string; policy?: InventoryPolicy }) {
    const queryClient = useQueryClient();
    const initial = initialForm(policy);
    const [mode, setMode] = useState<InventoryPolicyMode>(initial.mode);
    const [patterns, setPatterns] = useState(initial.patterns);
    const [collect, setCollect] = useState(initial.collect);
    const [saving, setSaving] = useState(false);

    const save = async () => {
        setSaving(true);
        try {
            const next = await setInventoryPolicy(projectID, {
                mode,
                redact_patterns: parsePatterns(patterns),
                collect,
                collect_env: collect.environment,
                collect_history: collect.command_history,
            });
            queryClient.setQueryData(["inventoryPolicy", projectID], next);
            toast.success("Inventory policy saved");
        } catch (e) {
            toast.error(saveErrorMessage(e));
        } finally {
            setSaving(false);
        }
    };

    const current = MODES.find((m) => m.value === mode);
    const locked = saving || !policy;
    return (
        <Card header="Host inventory" padding={5}>
            <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
                <label
                    style={{
                        display: "flex",
                        alignItems: "center",
                        justifyContent: "space-between",
                        gap: space[4],
                        fontSize: font.size.sm,
                        color: palette.textPrimary,
                    }}
                >
                    Collection and redaction
                    <select
                        aria-label="Inventory policy mode"
                        value={mode}
                        disabled={locked}
                        onChange={(e) => setMode(e.target.value as InventoryPolicyMode)}
                        style={{
                            padding: `${space[1]} ${space[2]}`,
                            borderRadius: radius.sm,
                            border: `1px solid ${palette.border}`,
                            background: palette.surface,
                            color: palette.textPrimary,
                            fontSize: font.size.xs,
                        }}
                    >
                        {MODES.map((m) => (
                            <option key={m.value} value={m.value}>
                                {m.label}
                            </option>
                        ))}
                    </select>
                </label>
                <div style={{ color: palette.textSecondary, fontSize: font.size.xs, lineHeight: 1.5 }}>
                    {current?.note}
                </div>
                {mode === "masked" && (
                    <label style={{ display: "flex", flexDirection: "column", gap: space[1], fontSize: font.size.xs }}>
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
                                fontFamily: font.mono,
                                fontSize: font.size.xs,
                                padding: space[2],
                                borderRadius: radius.sm,
                                border: `1px solid ${palette.border}`,
                                background: palette.surface,
                                color: palette.textPrimary,
                            }}
                        />
                    </label>
                )}
                {mode !== "disabled" && (
                    <CollectToggles
                        value={collect}
                        disabled={locked}
                        onChange={(kind, on) => setCollect((c) => ({ ...c, [kind]: on }))}
                    />
                )}
                <div style={{ display: "flex", justifyContent: "flex-end" }}>
                    <Button type="button" size="sm" onClick={() => void save()} disabled={locked}>
                        {saving ? "Saving…" : "Save"}
                    </Button>
                </div>
                <div style={{ color: palette.textMuted, fontSize: font.size.xs, lineHeight: 1.5 }}>
                    Viewing values needs inventory:secrets, the command history
                    inventory:history and collecting on demand inventory:refresh. Every
                    view, collection and policy change is recorded in the activity log.
                </div>
            </div>
        </Card>
    );
}

function CollectToggle({
    label,
    checked,
    disabled,
    onChange,
}: {
    label: string;
    checked: boolean;
    disabled: boolean;
    onChange: (v: boolean) => void;
}) {
    return (
        <label style={{ display: "flex", alignItems: "center", gap: space[2], color: palette.textPrimary }}>
            <input
                type="checkbox"
                aria-label={`Collect ${label.toLowerCase()} automatically`}
                checked={checked}
                disabled={disabled}
                onChange={(e) => onChange(e.target.checked)}
            />
            {label}
        </label>
    );
}

function CollectToggles({
    value,
    disabled,
    onChange,
}: {
    value: CollectSwitches;
    disabled: boolean;
    onChange: (kind: InventoryKind, on: boolean) => void;
}) {
    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[1], fontSize: font.size.xs }}>
            <span style={{ color: palette.textSecondary }}>
                Collect automatically, when an agent connects and on the server&apos;s schedule.
                &ldquo;Collect now&rdquo; on a host works either way.
            </span>
            {COLLECT_KINDS.map(({ kind, label }) => (
                <CollectToggle
                    key={kind}
                    label={label}
                    checked={value[kind]}
                    disabled={disabled}
                    onChange={(on) => onChange(kind, on)}
                />
            ))}
        </div>
    );
}
