import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";

import Card from "../../components/Card";
import {
    InventoryKind,
    InventoryPolicy,
    InventoryPolicyMode,
    getInventoryPolicy,
    setInventoryPolicy,
} from "../../lib/api";
import { humanizeError } from "../../lib/humanizeError";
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
            footer="Viewing values needs inventory:secrets, the command history inventory:history and collecting on demand inventory:refresh. Every view, collection and policy change is recorded in the activity log."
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
                            Collect automatically, when an agent connects and on the server&apos;s schedule.
                            &ldquo;Collect now&rdquo; on a host works either way.
                        </legend>
                        {COLLECT_KINDS.map(({ kind, label }) => (
                            <CheckboxLabel
                                key={kind}
                                checked={collect[kind]}
                                disabled={locked}
                                onChange={(on) => setCollect((c) => ({ ...c, [kind]: on }))}
                            >
                                {label}
                            </CheckboxLabel>
                        ))}
                    </fieldset>
                )}
            </div>
        </Card>
    );
}
