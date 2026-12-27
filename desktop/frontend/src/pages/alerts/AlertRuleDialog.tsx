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
import { severityOptions } from "@/lib/severity";
import { ruleName } from "@/lib/sentence";

import AlertRulePreview from "./AlertRulePreview";
import { ALERT_KINDS, alertKindOptions, kindOf, METRICS, NEW_ITEMS, severityOfFinding } from "./kinds";
import { t, useT } from "@/i18n";
import type { StillHere } from "@/components/useAction";

type Draft = Pick<AlertRule, "kind" | "name" | "severity" | "params" | "scope" | "channels">;

const newDraft = (kind: AlertKind): Draft => {
    const { severity, params } = ALERT_KINDS[kind];
    return { kind, name: t(`alerts:kind.${kind}`), severity, params, scope: {}, channels: [] };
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
    const t = useT();
    // As the list shows it; the rule keeps the stored name until it is changed.
    const shown = rule && ruleName(rule.kind, rule.name, rule.default_name);
    const [draft, setDraft] = useState<Draft>(() => (rule ? { ...rule, name: shown! } : newDraft("host_offline")));
    const set = (change: Partial<Draft>) => setDraft({ ...draft, ...change });
    const { kind, name, severity, params, scope, channels } = draft;
    const incomplete = !name.trim() || Object.keys(kindOf(kind)?.params ?? {}).some((p) => {
        const value = params[p as keyof AlertRuleParams];
        return Array.isArray(value) ? value.length === 0 : !value;
    });
    const ownSeverity = !severityOfFinding(kind);

    async function save(here: StillHere) {
        const fields = { name: name === shown ? rule!.name : name.trim(), params, scope, channel_ids: channels.map((w) => w.id), ...(ownSeverity && { severity }) };
        await (rule ? updateAlertRule(projectID, rule.id, fields) : createAlertRule(projectID, { ...fields, kind, enabled: true }));
        toast.success(t(rule ? "alerts:rule.saved" : "alerts:rule.added"));
        await onSaved();
        if (here()) onClose();
    }

    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && onClose()}
            title={t(rule ? "alerts:rule.edit" : "alerts:rule.add")}
            description={t(rule ? "alerts:rule.editNote" : "alerts:rule.addNote")}
            submitLabel={t(rule ? "common:actions.save" : "alerts:rule.add")}
            submitDisabled={incomplete}
            onSubmit={save}
            data-testid="alert-rule-dialog"
        >
            {!rule && (
                <Field label={t("alerts:rule.watchFor")}>
                    <OptionSelect
                        aria-label={t("alerts:rule.watchFor")}
                        value={kind}
                        onChange={(k) => setDraft({ ...newDraft(k as AlertKind), scope: kindOf(k)?.noHost ? {} : scope, channels })}
                        options={alertKindOptions()}
                    />
                </Field>
            )}
            <p className="text-sm text-text-secondary">{!incomplete && kindOf(kind)?.when(params)}</p>
            <Field label={t("alerts:column.name")} required>
                <Input value={name} maxLength={100} onChange={(e) => set({ name: e.target.value })} />
            </Field>
            <Params params={params} onChange={(p) => set({ params: { ...params, ...p } })} />
            {ownSeverity && (
                <SeverityField label={t("alerts:rule.severity")} value={severity} onChange={(s) => set({ severity: s })} />
            )}
            {!kindOf(kind)?.noHost && (
                <ScopeFields
                    projectID={projectID}
                    scope={scope}
                    except={{ example: "alerts=off", hint: t("alerts:rule.exceptHint") }}
                    onChange={(s) => set({ scope: { ...scope, ...s } })}
                />
            )}
            <ChannelFields projectID={projectID} chosen={channels} onChange={(w) => set({ channels: w })} />
            <Preview projectID={projectID} draft={draft} disabled={incomplete} />
        </FormDialog>
    );
}

function SeverityField({ label, value, onChange }: { label: string; value?: Severity; onChange: (s: Severity) => void }) {
    return (
        <Field label={label}>
            <OptionSelect aria-label={label} value={value ?? ""} onChange={(s) => onChange(s as Severity)} options={severityOptions()} />
        </Field>
    );
}

const NUMBERS = [
    { key: "failures", min: 1, max: 10_000 },
    { key: "window_min", min: 1, max: 1440 },
    { key: "offline_min", min: 2, max: 43_200 },
    { key: "limit_percent", min: 5, max: 100 },
    { key: "high_min", min: 1, max: 1440 },
    { key: "within_days", min: 1, max: 14 },
] as const;


// Params are the limits this kind of rule has.
function Params({ params, onChange }: { params: AlertRuleParams; onChange: (change: AlertRuleParams) => void }) {
    const t = useT();
    const numbers = NUMBERS.filter((n) => n.key in params);
    return (
        <>
            {params.metric && (
                <Field label={t("alerts:rule.usageOf")}>
                    <OptionSelect
                        aria-label={t("alerts:rule.usageOf")}
                        value={params.metric}
                        onChange={(m) => {
                            const metric = m as keyof typeof METRICS;
                            onChange({ metric, ...METRICS[metric].limits });
                        }}
                        options={(Object.keys(METRICS) as (keyof typeof METRICS)[]).map((m) => ({ value: m, label: t(`alerts:metric.${m}`) }))}
                    />
                </Field>
            )}
            {numbers.length > 0 && (
                <div className="grid gap-4 sm:grid-cols-2">
                    {numbers.map(({ key, min, max }) => (
                        <Field key={key} label={t(`alerts:param.${key}`)} required>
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
                <SeverityField label={t("alerts:rule.fromSeverity")} value={params.min_severity} onChange={(s) => onChange({ min_severity: s })} />
            )}
        </>
    );
}

function ItemFields({ items, onChange }: { items: AlertItem[]; onChange: (items: AlertItem[]) => void }) {
    const t = useT();
    return (
        <fieldset className="grid gap-2 text-sm">
            <legend className="mb-1.5 font-medium">{t("alerts:rule.newItems")}</legend>
            {NEW_ITEMS.map((item) => (
                <CheckboxLabel
                    key={item}
                    checked={items.includes(item)}
                    onChange={(on) => onChange(on ? [...items, item] : items.filter((i) => i !== item))}
                >
                    {t(`alerts:item.${item}`)}
                </CheckboxLabel>
            ))}
            {items.includes("program") && <p className="text-text-secondary">{t("alerts:rule.programs")}</p>}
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
    const t = useT();
    const { data, error } = useAlertChannels(projectID);
    return (
        <fieldset className="grid gap-2 text-sm">
            <legend className="mb-1.5 font-medium">{t("alerts:rule.sendTo")}</legend>
            <InlineError error={error} what={t("alerts:rule.channelsFailed")} />
            {data?.channels.map((w) => (
                <CheckboxLabel
                    key={w.id}
                    checked={chosen.some((c) => c.id === w.id)}
                    onChange={(on) => onChange(on ? [...chosen, w] : chosen.filter((c) => c.id !== w.id))}
                >
                    {w.name}
                    {!w.enabled && t("alerts:rule.channelOff")}
                </CheckboxLabel>
            ))}
            {data?.channels.length === 0 && (
                <p className="text-text-secondary">{t("alerts:rule.noChannels")}</p>
            )}
        </fieldset>
    );
}

function Preview({ projectID, draft, disabled }: { projectID: string; draft: Draft; disabled: boolean }) {
    const t = useT();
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
                    {t("alerts:preview.do")}
                </Button>
            </div>
            {current && <InlineError error={error} what={t("alerts:preview.failed")} />}
            {current && data && <AlertRulePreview kind={kind} preview={data} />}
        </div>
    );
}
