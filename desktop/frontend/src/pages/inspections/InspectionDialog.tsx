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

import { CHECKS, CHECK_IDS, baseline, newCheck, weekdayLabel } from "./inspections";

type Draft = Omit<InspectionFields, "schedule"> & { schedule?: InspectionSchedule };

const newDraft = (): Draft => ({ name: "Baseline", checks: baseline(), scope: {}, only_new_failures: false });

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
    const [draft, setDraft] = useState<Draft>(() => (inspection ? draftOf(inspection) : newDraft()));
    const set = (change: Partial<Draft>) => setDraft({ ...draft, ...change });
    const { name, checks, scope, schedule, only_new_failures } = draft;

    async function save() {
        const fields: InspectionFields = { ...draft, name: name.trim(), schedule: schedule ?? {} };
        await (inspection ? updateInspection(projectID, inspection.id, fields) : createInspection(projectID, fields));
        toast.success(inspection ? "Inspection saved" : "Inspection added");
        await onSaved();
        onClose();
    }

    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && onClose()}
            wide
            title={inspection ? "Edit inspection" : "Add inspection"}
            description={
                inspection
                    ? "Runs that ended keep the checks and hosts they had."
                    : "It judges the data the server has already and asks no host for anything."
            }
            submitLabel={inspection ? "Save" : "Add inspection"}
            submitDisabled={!name.trim() || checks.length === 0 || (!!schedule && (!schedule.at || !schedule.time_zone.trim()))}
            onSubmit={save}
            data-testid="inspection-dialog"
        >
            <Field label="Name" required>
                <Input value={name} maxLength={100} onChange={(e) => set({ name: e.target.value })} />
            </Field>
            <ScopeFields
                projectID={projectID}
                scope={scope}
                except={{ example: "env=test", hint: "For hosts that need not pass." }}
                onChange={(s) => set({ scope: { ...scope, ...s } })}
            />
            <ScheduleFields schedule={schedule} had={!!inspection?.schedule} onChange={(s) => set({ schedule: s })} />
            <CheckFields checks={checks} onChange={(c) => set({ checks: c })} />
            <div className="grid gap-1 text-sm">
                <CheckboxLabel checked={only_new_failures} onChange={(on) => set({ only_new_failures: on })}>
                    Tell channels only when something newly fails
                </CheckboxLabel>
                <p className="text-xs text-text-muted">For channels that have “An inspection ends” turned on, under Alerts → Channels.</p>
            </div>
        </FormDialog>
    );
}

const EVERY = [
    { value: "", label: "Only by hand" },
    { value: "day", label: "Every day" },
    { value: "week", label: "Every week" },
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
    const zones = useId();
    const choose = (every: string) => {
        if (every !== "day" && every !== "week") return onChange(undefined);
        const { at = "03:00", time_zone = ownZone(), weekday = "monday" } = schedule ?? {};
        onChange({ every, at, time_zone, ...(every === "week" && { weekday }) });
    };
    return (
        <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Run it" hint={had && !schedule ? "Its day and time are not kept: to turn it on again, set them again." : undefined}>
                <OptionSelect aria-label="Run it" value={schedule?.every ?? ""} onChange={choose} options={EVERY} />
            </Field>
            {schedule?.every === "week" && (
                <Field label="On">
                    <OptionSelect
                        aria-label="On"
                        value={schedule.weekday ?? ""}
                        onChange={(d) => onChange({ ...schedule, weekday: d as InspectionSchedule["weekday"] })}
                        options={WEEKDAYS.map((d) => ({ value: d, label: weekdayLabel(d) }))}
                    />
                </Field>
            )}
            {schedule && (
                <>
                    <Field label="At" required>
                        <Input type="time" required value={schedule.at} onChange={(e) => onChange({ ...schedule, at: e.target.value })} />
                    </Field>
                    <Field label="Time zone" required>
                        <Input list={zones} required value={schedule.time_zone} onChange={(e) => onChange({ ...schedule, time_zone: e.target.value })} />
                    </Field>
                    <datalist id={zones}>{Intl.supportedValuesOf("timeZone").map((z) => <option key={z} value={z} />)}</datalist>
                </>
            )}
        </div>
    );
}

function CheckFields({ checks, onChange }: { checks: InspectionCheck[]; onChange: (checks: InspectionCheck[]) => void }) {
    return (
        <fieldset className="grid gap-1 text-sm">
            <legend className="mb-1.5 font-medium">Checks</legend>
            <p className="mb-1 text-xs text-text-muted">
                Findings below the severity are only a warning. When the data about a host is older than you allow, its result is unknown.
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
                                    <span className="font-medium text-text-primary">{CHECKS[id].label}</span>
                                </CheckboxLabel>
                                <p className="pl-6 text-xs text-text-secondary">{CHECKS[id].about}</p>
                            </div>
                            {check && (
                                <CheckParams
                                    check={check}
                                    label={CHECKS[id].label}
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
    return (
        <div className="flex flex-wrap items-center gap-2 pl-6 text-xs text-text-secondary sm:pl-0">
            {check.severity && (
                <OptionSelect
                    aria-label={`${label}: fails from severity`}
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
                        aria-label={`${label}: percent`}
                        className="h-8 w-20"
                        required
                        min={1}
                        max={100}
                        value={check.percent}
                        onChange={(percent) => onChange({ percent })}
                    />
                    % full
                </label>
            )}
            <label className="flex items-center gap-1.5">
                up to
                <NumberInput
                    aria-label={`${label}: data up to hours old`}
                    className="h-8 w-20"
                    required
                    min={1}
                    max={8760}
                    value={check.max_age_hours}
                    onChange={(max_age_hours) => onChange({ max_age_hours })}
                />
                hours old
            </label>
        </div>
    );
}

// Ports keeps what is typed, so that a separator does not vanish.
function Ports({ label, ports, onChange }: { label: string; ports: string[]; onChange: (ports: string[]) => void }) {
    const [text, setText] = useState(ports.join(", "));
    return (
        <Input
            aria-label={`${label}: ports`}
            className="h-8 w-48 font-mono"
            placeholder="22, 443, 53/udp"
            value={text}
            onChange={(e) => {
                setText(e.target.value);
                onChange(e.target.value.split(/[\s,]+/).filter(Boolean));
            }}
        />
    );
}
