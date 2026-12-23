import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";

import Card from "../../components/Card";
import {
    InventoryPolicy,
    InventoryPolicyMode,
    getInventoryPolicy,
    setInventoryPolicy,
} from "../../lib/api";
import { humanizeError } from "../../lib/humanizeError";
import { OPT_IN_KIND, POLICY_KINDS, type PolicyKind } from "../../lib/inventoryKinds";
import InlineError from "@/components/InlineError";
import Field from "@/components/Field";
import OptionSelect from "@/components/OptionSelect";
import CheckboxLabel from "@/components/CheckboxLabel";
import SettingRow from "@/components/SettingRow";
import { Textarea } from "@/components/ui/textarea";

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
        note: "Stop collecting. Data already stored stays readable.",
    },
];

type CollectSwitches = Partial<Record<PolicyKind, boolean>>;

// collectSwitches reads the policy's switches. Only the kinds the server
// names are offered: it refuses one it does not know. A server without
// the map has the first two.
function collectSwitches(policy?: InventoryPolicy): CollectSwitches {
    return (
        policy?.collect ?? {
            environment: policy?.collect_env ?? true,
            command_history: policy?.collect_history ?? true,
        }
    );
}

function parsePatterns(text: string): string[] {
    return text
        .split("\n")
        .map((l) => l.trim())
        .filter((l) => l !== "");
}

// InventoryPolicyCard edits the project's host inventory policy
// (#460): what is collected and how values are masked. Hosts inherit it unless they set their own.
export default function InventoryPolicyCard({ projectID }: { projectID: string }) {
    const policyQuery = useQuery({
        queryKey: ["inventoryPolicy", projectID],
        queryFn: () => getInventoryPolicy(projectID),
    });
    const policy = policyQuery.data;
    if (policyQuery.error) {
        return (
            <Card header="Host inventory">
                <InlineError error={policyQuery.error} onRetry={policyQuery.refetch} />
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
            toast.error(`Inventory policy: ${humanizeError(e)}`);
        } finally {
            setSaving(false);
        }
    };

    const current = MODES.find((m) => m.value === mode);
    const locked = saving || !policy;
    return (
        <Card
            header="Host inventory"
            actions={
                <Button type="button" size="sm" onClick={() => void save()} loading={saving} disabled={!policy}>
                    Save
                </Button>
            }
            footer="Viewing values needs inventory:secrets, the command history and logins inventory:history, and collecting on demand inventory:refresh. Every view, collection and policy change is recorded in the activity log. A change does not reach host reports that are stored."
        >
            <SettingRow
                label="Collection and redaction"
                description={current?.note}
                borderless={mode === "disabled"}
            >
                <OptionSelect
                    size="sm"
                    className="min-w-32"
                    aria-label="Inventory policy mode"
                    value={mode}
                    disabled={locked}
                    options={MODES}
                    onChange={(v) => setMode(v as InventoryPolicyMode)}
                />
            </SettingRow>
            <div className="grid gap-4 [&:not(:empty)]:pt-3">
                {mode === "masked" && (
                    <Field
                        label="Redact patterns"
                        hint="Variable name patterns to mask, one per line (* and ? wildcards, case-insensitive). Leave empty for the defaults."
                    >
                        <Textarea
                            className="font-mono text-xs"
                            value={patterns}
                            disabled={saving}
                            onChange={(e) => setPatterns(e.target.value)}
                            rows={5}
                            placeholder={(policy?.default_redact_patterns ?? []).join("\n")}
                        />
                    </Field>
                )}
                {mode !== "disabled" && (
                    <fieldset className="grid gap-1">
                        <legend className="mb-1 text-xs text-text-muted">
                            Collect automatically, when an agent connects and on the server&apos;s schedule, and record usage all the time.
                            &ldquo;Collect now&rdquo; on a host works either way, except for neighbours.
                        </legend>
                        {POLICY_KINDS.filter(({ kind }) => kind in collect).map(({ kind, label }) => (
                            <CheckboxLabel
                                key={kind}
                                checked={collect[kind] ?? kind !== OPT_IN_KIND}
                                disabled={locked}
                                onChange={(on) => setCollect((c) => ({ ...c, [kind]: on }))}
                            >
                                {label}
                            </CheckboxLabel>
                        ))}
                        {OPT_IN_KIND in collect && (
                            <p className="mt-1 text-xs text-text-muted">
                                Neighbours are the machines that a host sees on its networks, also those of other people. They are off
                                unless you switch them on, and while they are off &ldquo;Collect now&rdquo; does not work for them. Switching
                                them off again keeps what is stored.
                            </p>
                        )}
                    </fieldset>
                )}
            </div>
        </Card>
    );
}
