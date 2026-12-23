import { useId, useState } from "react";
import { toast } from "sonner";

import CheckboxLabel from "@/components/CheckboxLabel";
import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import { ScopeFields } from "@/components/HostScope";
import NumberInput from "@/components/NumberInput";
import OptionSelect from "@/components/OptionSelect";
import { Input } from "@/components/ui/input";
import {
    type Inspection,
    type InspectionCheck,
    type InspectionFields,
    type InspectionSchedule,
    type Severity,
    WEEKDAYS,
    createInspection,
    updateInspection,
} from "@/lib/api";
import { severityOptions } from "@/lib/severity";

import { CHECK_IDS, baseline, checkLabel, newCheck, weekdayLabel } from "./inspections";
import { type T, t, useT } from "@/i18n";

type Draft = Omit<InspectionFields, "schedule"> & { schedule?: InspectionSchedule };

const newDraft = (): Draft => ({ name: t("inspections:dialog.firstName"), checks: baseline(), scope: {}, only_new_failures: false });

const draftOf = ({ name, checks, scope, schedule, only_new_failures }: Inspection): Draft => ({ name, checks, scope, schedule, only_new_failures });

// InspectionDialog adds an inspection, or edits one. A new one starts with
// every check that needs no answer.
export default function InspectionDialog({
    projectID,
    inspection,
    onClose,
    onSaved,
}: {
    projectID: string;
    inspection: Inspection | null;
    onClose: () => void;
    onSaved: () => unknown;
}) {
    const t = useT();
    const [draft, setDraft] = useState<Draft>(() => (inspection ? draftOf(inspection) : newDraft()));
    const set = (change: Partial<Draft>) => setDraft({ ...draft, ...change });
    const { name, checks, scope, schedule, only_new_failures } = draft;

    async function save() {
        const fields: InspectionFields = { ...draft, name: name.trim(), schedule: schedule ?? {} };
        await (inspection ? updateInspection(projectID, inspection.id, fields) : createInspection(projectID, fields));
        toast.success(t(inspection ? "inspections:dialog.saved" : "inspections:dialog.added"));
        await onSaved();
        onClose();
    }

    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && onClose()}
            wide
            title={t(inspection ? "inspections:dialog.edit" : "inspections:add")}
            description={t(inspection ? "inspections:dialog.editNote" : "inspections:dialog.addNote")}
            submitLabel={t(inspection ? "common:actions.save" : "inspections:add")}
            submitDisabled={!name.trim() || checks.length === 0 || (!!schedule && (!schedule.at || !schedule.time_zone.trim()))}
            onSubmit={save}
            data-testid="inspection-dialog"
        >
            <Field label={t("inspections:dialog.name")} required>
                <Input value={name} maxLength={100} onChange={(e) => set({ name: e.target.value })} />
            </Field>
            <ScopeFields
                projectID={projectID}
                scope={scope}
                except={{ example: "env=test", hint: t("inspections:dialog.exceptHint") }}
                onChange={(s) => set({ scope: { ...scope, ...s } })}
            />
            <ScheduleFields schedule={schedule} had={!!inspection?.schedule} onChange={(s) => set({ schedule: s })} />
            <CheckFields checks={checks} onChange={(c) => set({ checks: c })} />
            <div className="grid gap-1 text-sm">
                <CheckboxLabel checked={only_new_failures} onChange={(on) => set({ only_new_failures: on })}>
                    {t("inspections:dialog.onlyNew")}
                </CheckboxLabel>
                <p className="text-xs text-text-muted">{t("inspections:dialog.onlyNewHint")}</p>
            </div>
        </FormDialog>
    );
}

const everyOptions = (t: T) => [
    { value: "", label: t("inspections:dialog.byHand") },
    { value: "day", label: t("inspections:dialog.everyDay") },
    { value: "week", label: t("inspections:dialog.everyWeek") },
];

const ownZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";

function ScheduleFields({
    schedule,
    had,
    onChange,
}: {
    schedule?: InspectionSchedule;
    /** It has one now, which is lost without a new one. */
    had: boolean;
    onChange: (s?: InspectionSchedule) => void;
}) {
    const t = useT();
    const zones = useId();
    const choose = (every: string) => {
        if (every !== "day" && every !== "week") return onChange(undefined);
        const { at = "03:00", time_zone = ownZone(), weekday = "monday" } = schedule ?? {};
        onChange({ every, at, time_zone, ...(every === "week" && { weekday }) });
    };
    return (
        <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t("inspections:dialog.runIt")} hint={had && !schedule ? t("inspections:dialog.scheduleLost") : undefined}>
                <OptionSelect aria-label={t("inspections:dialog.runIt")} value={schedule?.every ?? ""} onChange={choose} options={everyOptions(t)} />
            </Field>
            {schedule?.every === "week" && (
                <Field label={t("inspections:dialog.on")}>
                    <OptionSelect
                        aria-label={t("inspections:dialog.on")}
                        value={schedule.weekday ?? ""}
                        onChange={(d) => onChange({ ...schedule, weekday: d as InspectionSchedule["weekday"] })}
                        options={WEEKDAYS.map((d) => ({ value: d, label: weekdayLabel(d) }))}
                    />
                </Field>
            )}
            {schedule && (
                <>
                    <Field label={t("inspections:dialog.at")} required>
                        <Input type="time" required value={schedule.at} onChange={(e) => onChange({ ...schedule, at: e.target.value })} />
                    </Field>
                    <Field label={t("inspections:dialog.zone")} required>
                        <Input list={zones} required value={schedule.time_zone} onChange={(e) => onChange({ ...schedule, time_zone: e.target.value })} />
                    </Field>
                    <datalist id={zones}>{Intl.supportedValuesOf("timeZone").map((z) => <option key={z} value={z} />)}</datalist>
                </>
            )}
        </div>
    );
}

function CheckFields({ checks, onChange }: { checks: InspectionCheck[]; onChange: (checks: InspectionCheck[]) => void }) {
    const t = useT();
    return (
        <fieldset className="grid gap-1 text-sm">
            <legend className="mb-1.5 font-medium">{t("inspections:column.checks")}</legend>
            <p className="mb-1 text-xs text-text-muted">
                {t("inspections:dialog.checksHint")}
            </p>
            <ul className="divide-y divide-border rounded-md border border-border">
                {CHECK_IDS.map((id) => {
                    const check = checks.find((c) => c.check === id);
                    return (
                        <li key={id} className="grid items-center gap-x-4 gap-y-2 px-3 py-2 sm:grid-cols-[minmax(0,1fr)_auto]">
                            <div>
                                <CheckboxLabel
                                    checked={!!check}
                                    onChange={(on) => onChange(on ? [...checks, newCheck(id)] : checks.filter((c) => c !== check))}
                                >
                                    <span className="font-medium text-text-primary">{checkLabel(id)}</span>
                                </CheckboxLabel>
                                <p className="pl-6 text-xs text-text-secondary">{t(`inspections:about.${id}`)}</p>
                            </div>
                            {check && (
                                <CheckParams
                                    check={check}
                                    label={checkLabel(id)}
                                    onChange={(p) => onChange(checks.map((c) => (c === check ? { ...c, ...p } : c)))}
                                />
                            )}
                        </li>
                    );
                })}
            </ul>
        </fieldset>
    );
}

interface ParamsProps {
    check: InspectionCheck;
    label: string;
    onChange: (change: Partial<InspectionCheck>) => void;
}

function CheckParams({ check, label, onChange }: ParamsProps) {
    const t = useT();
    return (
        <div className="flex flex-wrap items-center gap-2 pl-6 text-xs text-text-secondary sm:pl-0">
            {check.severity && (
                <OptionSelect
                    aria-label={t("inspections:dialog.severityOf", { check: label })}
                    className="h-8 w-28"
                    value={check.severity}
                    onChange={(s) => onChange({ severity: s as Severity })}
                    options={severityOptions()}
                />
            )}
            {/* The server leaves an empty list out. */}
            {check.check === "allowed_ports" && <Ports label={label} ports={check.ports ?? []} onChange={(ports) => onChange({ ports })} />}
            {check.check === "disk" && (
                <label className="flex items-center gap-1.5">
                    <NumberInput
                        aria-label={t("inspections:dialog.percentOf", { check: label })}
                        className="h-8 w-20"
                        required
                        min={1}
                        max={100}
                        value={check.percent}
                        onChange={(percent) => onChange({ percent })}
                    />
                    {t("inspections:dialog.full")}
                </label>
            )}
            <label className="flex items-center gap-1.5">
                {t("inspections:dialog.upTo")}
                <NumberInput
                    aria-label={t("inspections:dialog.ageOf", { check: label })}
                    className="h-8 w-20"
                    required
                    min={1}
                    max={8760}
                    value={check.max_age_hours}
                    onChange={(max_age_hours) => onChange({ max_age_hours })}
                />
                {t("inspections:dialog.hoursOld")}
            </label>
        </div>
    );
}

// Ports keeps what is typed, so that a separator does not vanish.
function Ports({ label, ports, onChange }: { label: string; ports: string[]; onChange: (ports: string[]) => void }) {
    const t = useT();
    const [text, setText] = useState(ports.join(", "));
    return (
        <Input
            aria-label={t("inspections:dialog.portsOf", { check: label })}
            className="h-8 w-48 font-mono"
            // i18n-ignore: example ports
            placeholder="22, 443, 53/udp"
            value={text}
            onChange={(e) => {
                setText(e.target.value);
                onChange(e.target.value.split(/[\s,]+/).filter(Boolean));
            }}
        />
    );
}
