import { useMutation } from "@tanstack/react-query";
import { useId, useState } from "react";
import { toast } from "sonner";

import CheckboxLabel from "@/components/CheckboxLabel";
import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import InlineError from "@/components/InlineError";
import NumberInput from "@/components/NumberInput";
import OptionSelect from "@/components/OptionSelect";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
    type AlertKind,
    type AlertRule,
    type AlertRuleParams,
    type AlertRuleScope,
    type Severity,
    createAlertRule,
    previewAlertRule,
    updateAlertRule,
} from "@/lib/api";
import { useAlertChannels } from "@/lib/queries/alerts";
import { useHostFilters } from "@/lib/queries/hosts";

import AlertRulePreview from "./AlertRulePreview";
import { ALERT_KINDS, METRICS, SEVERITIES, kindOf } from "./kinds";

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
    const incomplete = !name.trim() || Object.keys(kindOf(kind)?.params ?? {}).some((p) => !params[p as keyof AlertRuleParams]);
    // Its alerts have the severity of their finding.
    const ownSeverity = kind !== "finding_new";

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
            <ScopeFields projectID={projectID} scope={scope} onChange={(s) => set({ scope: { ...scope, ...s } })} />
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
            {"min_severity" in params && (
                <SeverityField label="Findings from this severity" value={params.min_severity} onChange={(s) => onChange({ min_severity: s })} />
            )}
        </>
    );
}

// ScopeFields say which hosts a rule covers. A tag need not exist yet.
function ScopeFields({
    projectID,
    scope,
    onChange,
}: {
    projectID: string;
    scope: AlertRuleScope;
    onChange: (change: AlertRuleScope) => void;
}) {
    const list = useId();
    const { data } = useHostFilters(projectID);
    return (
        <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Only hosts with the tag" hint="A key, or key=value. Empty: all hosts.">
                <Input list={list} className="font-mono" placeholder="env=prod" value={scope.tag ?? ""} onChange={(e) => onChange({ tag: e.target.value })} />
            </Field>
            <Field label="Except hosts with the tag" hint="For hosts that should stay quiet.">
                <Input list={list} className="font-mono" placeholder="alerts=off" value={scope.not_tag ?? ""} onChange={(e) => onChange({ not_tag: e.target.value })} />
            </Field>
            <datalist id={list}>{data?.tag.map((t) => <option key={t.value} value={t.value} />)}</datalist>
        </div>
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
