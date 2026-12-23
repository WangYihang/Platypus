import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";

import CheckboxLabel from "@/components/CheckboxLabel";
import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import { ScopeFields } from "@/components/HostScope";
import InlineError from "@/components/InlineError";
import NumberInput from "@/components/NumberInput";
import OptionSelect from "@/components/OptionSelect";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
    type AlertItem,
    type AlertKind,
    type AlertRule,
    type AlertRuleParams,
    type Severity,
    createAlertRule,
    previewAlertRule,
    updateAlertRule,
} from "@/lib/api";
import { useAlertChannels } from "@/lib/queries/alerts";

import AlertRulePreview from "./AlertRulePreview";
import { ALERT_KINDS, kindOf, METRICS, NEW_ITEMS, SEVERITIES, severityOfFinding } from "./kinds";

type Draft = Pick<AlertRule, "kind" | "name" | "severity" | "params" | "scope" | "channels">;

const KIND_OPTIONS = Object.entries(ALERT_KINDS).map(([value, { label }]) => ({ value, label }));

const newDraft = (kind: AlertKind): Draft => {
    const { label, severity, params } = ALERT_KINDS[kind];
    return { kind, name: label, severity, params, scope: {}, channels: [] };
};

// AlertRuleDialog adds a rule, or edits one: its name, limits, severity
// and hosts. The kind of a rule never changes.
export default function AlertRuleDialog({
    projectID,
    rule,
    onClose,
    onSaved,
}: {
    projectID: string;
    rule: AlertRule | null;
    onClose: () => void;
    onSaved: () => unknown;
}) {
    const [draft, setDraft] = useState<Draft>(() => rule ?? newDraft("host_offline"));
    const set = (change: Partial<Draft>) => setDraft({ ...draft, ...change });
    const { kind, name, severity, params, scope, channels } = draft;
    const incomplete = !name.trim() || Object.keys(kindOf(kind)?.params ?? {}).some((p) => {
        const value = params[p as keyof AlertRuleParams];
        return Array.isArray(value) ? value.length === 0 : !value;
    });
    const ownSeverity = !severityOfFinding(kind);

    async function save() {
        const fields = { name: name.trim(), params, scope, channel_ids: channels.map((w) => w.id), ...(ownSeverity && { severity }) };
        await (rule ? updateAlertRule(projectID, rule.id, fields) : createAlertRule(projectID, { ...fields, kind, enabled: true }));
        toast.success(rule ? "Rule saved" : "Rule added. It is on, for what happens from now on");
        await onSaved();
        onClose();
    }

    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && onClose()}
            title={rule ? "Edit rule" : "Add rule"}
            description={rule ? "Alerts that are already open stay as they are." : "It opens alerts for what happens from now on."}
            submitLabel={rule ? "Save" : "Add rule"}
            submitDisabled={incomplete}
            onSubmit={save}
            data-testid="alert-rule-dialog"
        >
            {!rule && (
                <Field label="Watch for">
                    <OptionSelect
                        aria-label="Watch for"
                        value={kind}
                        onChange={(k) => setDraft({ ...newDraft(k as AlertKind), scope, channels })}
                        options={KIND_OPTIONS}
                    />
                </Field>
            )}
            <p className="text-sm text-text-secondary">{!incomplete && kindOf(kind)?.when(params)}</p>
            <Field label="Name" required>
                <Input value={name} maxLength={100} onChange={(e) => set({ name: e.target.value })} />
            </Field>
            <Params params={params} onChange={(p) => set({ params: { ...params, ...p } })} />
            {ownSeverity && (
                <SeverityField label="Severity of its alerts" value={severity} onChange={(s) => set({ severity: s })} />
            )}
            <ScopeFields
                projectID={projectID}
                scope={scope}
                except={{ example: "alerts=off", hint: "For hosts that should stay quiet." }}
                onChange={(s) => set({ scope: { ...scope, ...s } })}
            />
            <ChannelFields projectID={projectID} chosen={channels} onChange={(w) => set({ channels: w })} />
            <Preview projectID={projectID} draft={draft} disabled={incomplete} />
        </FormDialog>
    );
}

function SeverityField({ label, value, onChange }: { label: string; value?: Severity; onChange: (s: Severity) => void }) {
    return (
        <Field label={label}>
            <OptionSelect aria-label={label} value={value ?? ""} onChange={(s) => onChange(s as Severity)} options={SEVERITIES} />
        </Field>
    );
}

const NUMBERS = [
    { key: "failures", label: "Failed logins, at least", min: 1, max: 10_000 },
    { key: "window_min", label: "Within minutes", min: 1, max: 1440 },
    { key: "offline_min", label: "Not seen for minutes", min: 2, max: 43_200 },
    { key: "limit_percent", label: "At least %", min: 5, max: 100 },
    { key: "high_min", label: "For minutes", min: 1, max: 1440 },
] as const;

const METRIC_OPTIONS = Object.entries(METRICS).map(([value, { label }]) => ({ value, label }));

// Params are the limits this kind of rule has.
function Params({ params, onChange }: { params: AlertRuleParams; onChange: (change: AlertRuleParams) => void }) {
    const numbers = NUMBERS.filter((n) => n.key in params);
    return (
        <>
            {params.metric && (
                <Field label="Usage of">
                    <OptionSelect
                        aria-label="Usage of"
                        value={params.metric}
                        onChange={(m) => {
                            const metric = m as keyof typeof METRICS;
                            onChange({ metric, ...METRICS[metric].limits });
                        }}
                        options={METRIC_OPTIONS}
                    />
                </Field>
            )}
            {numbers.length > 0 && (
                <div className="grid gap-4 sm:grid-cols-2">
                    {numbers.map(({ key, label, min, max }) => (
                        <Field key={key} label={label} required>
                            <NumberInput
                                required
                                min={min}
                                max={max}
                                step={1}
                                value={params[key]}
                                onChange={(n) => onChange({ [key]: n })}
                            />
                        </Field>
                    ))}
                </div>
            )}
            {params.items && <ItemFields items={params.items} onChange={(items) => onChange({ items })} />}
            {"min_severity" in params && (
                <SeverityField label="Findings from this severity" value={params.min_severity} onChange={(s) => onChange({ min_severity: s })} />
            )}
        </>
    );
}

function ItemFields({ items, onChange }: { items: AlertItem[]; onChange: (items: AlertItem[]) => void }) {
    return (
        <fieldset className="grid gap-2 text-sm">
            <legend className="mb-1.5 font-medium">New</legend>
            {(Object.keys(NEW_ITEMS) as AlertItem[]).map((item) => (
                <CheckboxLabel
                    key={item}
                    checked={items.includes(item)}
                    onChange={(on) => onChange(on ? [...items, item] : items.filter((i) => i !== item))}
                >
                    {NEW_ITEMS[item]}
                </CheckboxLabel>
            ))}
            {items.includes("program") && <p className="text-text-secondary">Updates and deployments bring new programs.</p>}
        </fieldset>
    );
}

function ChannelFields({
    projectID,
    chosen,
    onChange,
}: {
    projectID: string;
    chosen: AlertRule["channels"];
    onChange: (channels: AlertRule["channels"]) => void;
}) {
    const { data, error } = useAlertChannels(projectID);
    return (
        <fieldset className="grid gap-2 text-sm">
            <legend className="mb-1.5 font-medium">Send alerts to</legend>
            <InlineError error={error} what="Could not load the channels" />
            {data?.channels.map((w) => (
                <CheckboxLabel
                    key={w.id}
                    checked={chosen.some((c) => c.id === w.id)}
                    onChange={(on) => onChange(on ? [...chosen, w] : chosen.filter((c) => c.id !== w.id))}
                >
                    {w.name}
                    {!w.enabled && " (off)"}
                </CheckboxLabel>
            ))}
            {data?.channels.length === 0 && (
                <p className="text-text-secondary">No channels yet. Add one under Alerts → Channels to have alerts sent.</p>
            )}
        </fieldset>
    );
}

function Preview({ projectID, draft, disabled }: { projectID: string; draft: Draft; disabled: boolean }) {
    const { kind, params, scope } = draft;
    const asked = JSON.stringify({ kind, params, scope });
    const { mutate, data, error, isPending, variables } = useMutation({
        mutationFn: (rule: string) => previewAlertRule(projectID, JSON.parse(rule) as Pick<AlertRule, "kind" | "params" | "scope">),
    });
    // What was found for other limits says nothing about these.
    const current = variables === asked;
    return (
        <div className="grid gap-3">
            <div>
                <Button type="button" size="sm" variant="outline" disabled={disabled} loading={isPending} onClick={() => mutate(asked)}>
                    Preview on stored data
                </Button>
            </div>
            {current && <InlineError error={error} what="Could not preview" />}
            {current && data && <AlertRulePreview kind={kind} preview={data} />}
        </div>
    );
}
