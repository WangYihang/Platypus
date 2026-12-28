import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { useUnsaved } from "@/components/unsaved";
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
import { useT } from "@/i18n";

const MODES: readonly InventoryPolicyMode[] = ["full", "masked", "disabled"];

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
    const t = useT();
    const policyQuery = useQuery({
        queryKey: ["inventoryPolicy", projectID],
        queryFn: () => getInventoryPolicy(projectID),
    });
    const policy = policyQuery.data;
    if (policyQuery.error) {
        return (
            <Card header={t("settings:inventory.title")}>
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
    const t = useT();
    const queryClient = useQueryClient();
    const initial = initialForm(policy);
    const [mode, setMode] = useState<InventoryPolicyMode>(initial.mode);
    const [patterns, setPatterns] = useState(initial.patterns);
    const [collect, setCollect] = useState(initial.collect);
    const [saving, setSaving] = useState(false);

    useUnsaved(JSON.stringify({ mode, patterns, collect }) !== JSON.stringify(initial));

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
            toast.success(t("settings:inventory.saved"));
        } catch (e) {
            toast.error(t("settings:inventory.error", { error: humanizeError(e) }));
        } finally {
            setSaving(false);
        }
    };

    const locked = saving || !policy;
    return (
        <Card
            header={t("settings:inventory.title")}
            actions={
                <Button type="button" size="sm" onClick={() => void save()} loading={saving} disabled={!policy}>
                    {t("common:actions.save")}
                </Button>
            }
            footer={t("settings:inventory.footer")}
        >
            <SettingRow
                label={t("settings:inventory.label")}
                description={t(`settings:inventory.modeNote.${mode}`)}
                borderless={mode === "disabled"}
            >
                <OptionSelect
                    size="sm"
                    className="min-w-32"
                    aria-label={t("settings:inventory.modeLabel")}
                    value={mode}
                    disabled={locked}
                    options={MODES.map((m) => ({ value: m, label: t(`settings:inventory.mode.${m}`) }))}
                    onChange={(v) => setMode(v as InventoryPolicyMode)}
                />
            </SettingRow>
            <div className="grid gap-4 [&:not(:empty)]:pt-3">
                {mode === "masked" && (
                    <Field
                        label={t("settings:inventory.patterns")}
                        hint={t("settings:inventory.patternsHint")}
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
                            {t("settings:inventory.collect")}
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
                                {t("settings:inventory.neighbours")}
                            </p>
                        )}
                    </fieldset>
                )}
            </div>
        </Card>
    );
}
