import { useId, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { toast } from "sonner";

import CheckboxLabel from "@/components/CheckboxLabel";
import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import InlineError from "@/components/InlineError";
import NumberInput from "@/components/NumberInput";
import OptionSelect from "@/components/OptionSelect";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";
import { type BackupCheck, type BackupCheckFields, previewBackupCheck, saveBackupCheck } from "@/lib/api";
import { listWords } from "@/lib/listWords";
import { useHostFilters } from "@/lib/queries/hosts";
import { qk } from "@/lib/queryKeys";
import { useDebouncedValue } from "@/lib/useDebouncedValue";

import { reloadBackups, target } from "./backupText";
import type { StillHere } from "@/components/useAction";

type Kind = "files" | "restic" | "borg" | "unit";

/** What a kind starts with. Its example is only shown, not filled in. */
const KINDS: Record<Kind, { path?: string; example: string; age_only: boolean }> = {
    files: { example: "/var/backups/db/*.gz", age_only: false },
    restic: { example: "/srv/restic-repo/snapshots/*", age_only: true },
    borg: { path: "/root/.cache/borg/*/files", example: "/root/.cache/borg/*/files", age_only: true },
    unit: { example: "backup.timer", age_only: false },
};
const HOUR = 3600;
const DAY = 24 * HOUR;
const KIB = 1024;
const SIZES = { KiB: KIB, MiB: KIB ** 2, GiB: KIB ** 3 };
/** How many hosts are named. */
const NAMED = 5;

// A day has a few hours to spare, for a job that takes longer than yesterday.
const NEW: BackupCheckFields = { name: "", max_age_sec: 26 * HOUR };

function kindOf(c: BackupCheckFields): Kind {
    if (c.unit) return "unit";
    if (!c.age_only) return "files";
    if (c.path?.endsWith("/snapshots/*")) return "restic";
    return c.path?.includes("/borg/") ? "borg" : "files";
}

/** AddCheckButton opens the dialog for a new check. */
export function AddCheckButton({ projectID, disabled }: { projectID: string; disabled?: boolean }) {
    const t = useT();
    const [open, setOpen] = useState(false);
    return (
        <>
            <Button size="sm" disabled={disabled} onClick={() => setOpen(true)}>
                <Plus />
                {t("backups:add")}
            </Button>
            {open && <BackupCheckDialog projectID={projectID} close={() => setOpen(false)} />}
        </>
    );
}

// BackupCheckDialog adds a check or changes one. It says which hosts the check
// applies to before it is saved.
export default function BackupCheckDialog({ projectID, check, close }: { projectID: string; check?: BackupCheck; close: () => void }) {
    const t = useT();
    const queryClient = useQueryClient();
    const [was] = useState(check ?? NEW);
    const [kind, setKind] = useState(() => kindOf(was));
    const [name, setName] = useState(was.name);
    const [where, setWhere] = useState(() => target(was));
    const [tag, setTag] = useState(was.tag ?? "");
    const [ageOnly, setAgeOnly] = useState(!!was.age_only);
    const [age, setAge] = useState(() => amount(was.max_age_sec, HOUR, DAY));
    const [size, setSize] = useState(() => (was.min_size ? amount(was.min_size, SIZES.KiB, SIZES.MiB, SIZES.GiB) : { n: undefined, unit: SIZES.MiB }));

    const choose = (to: Kind) => {
        // What was typed stays, unless it cannot be meant any more.
        if (!where || where === KINDS[kind].path || (kind === "unit") !== (to === "unit")) setWhere(KINDS[to].path ?? "");
        setAgeOnly(KINDS[to].age_only);
        setKind(to);
    };
    const save = async (here: StillHere) => {
        const fields: BackupCheckFields = {
            name: name.trim(), tag: tag.trim(), max_age_sec: total(age),
            ...(kind === "unit"
                ? { unit: where.trim() }
                : { path: where.trim(), age_only: ageOnly, min_size: ageOnly ? 0 : total(size) }),
        };
        await saveBackupCheck(projectID, fields, check?.id);
        toast.success(t("backups:form.saved"));
        reloadBackups(queryClient, projectID);
        if (here()) close();
    };
    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && close()}
            title={t(check ? "backups:form.change" : "backups:form.new")}
            description={t("backups:notRestored")}
            submitLabel={t("backups:form.save")}
            cancelLabel={t("backups:cancel")}
            submitDisabled={!name.trim() || !where.trim() || !age.n}
            onSubmit={save}
        >
            <Field label={t("backups:form.kind")} hint={t(`backups:form.kindHint.${kind}`)}>
                <OptionSelect
                    value={kind}
                    onChange={(k) => choose(k as Kind)}
                    options={(Object.keys(KINDS) as Kind[]).map((k) => ({ value: k, label: t(`backups:form.kinds.${k}`) }))}
                />
            </Field>
            <Field label={t("backups:form.name")} required>
                <Input value={name} maxLength={100} placeholder={t("backups:form.nameExample")} onChange={(e) => setName(e.target.value)} />
            </Field>
            <Field
                label={t(kind === "unit" ? "backups:fact.unit" : "backups:fact.path")}
                hint={t(kind === "unit" ? "backups:form.unitHint" : "backups:form.pathHint")}
                required
            >
                <Input className="font-mono" value={where} placeholder={KINDS[kind].example} onChange={(e) => setWhere(e.target.value)} />
            </Field>
            <div className="grid gap-4 sm:grid-cols-2">
                <Amount
                    label={t("backups:fact.maxAge")}
                    hint={t("backups:form.maxAgeHint")}
                    unitLabel={t("backups:form.ageUnit")}
                    value={age}
                    onChange={setAge}
                    units={[
                        { value: String(HOUR), label: t("backups:form.hours") },
                        { value: String(DAY), label: t("backups:form.days") },
                    ]}
                />
                {kind !== "unit" && !ageOnly && (
                    <Amount
                        label={t("backups:fact.minSize")}
                        hint={t("backups:form.minSizeHint")}
                        unitLabel={t("backups:form.sizeUnit")}
                        value={size}
                        onChange={setSize}
                        units={Object.entries(SIZES).map(([label, size]) => ({ value: String(size), label }))}
                    />
                )}
            </div>
            {kind !== "unit" && (
                <CheckboxLabel checked={ageOnly} onChange={setAgeOnly}>
                    {t("backups:form.ageOnly")}
                </CheckboxLabel>
            )}
            <TagField projectID={projectID} value={tag} onChange={setTag} />
            <AppliesTo projectID={projectID} tag={tag.trim()} />
        </FormDialog>
    );
}

function TagField({ projectID, value, onChange }: { projectID: string; value: string; onChange: (to: string) => void }) {
    const t = useT();
    const tags = useId();
    const { data: filters } = useHostFilters(projectID);
    return (
        <>
            <Field label={t("backups:form.tag")} hint={t("backups:form.tagHint")}>
                {/* i18n-ignore: a tag */}
                <Input list={tags} className="font-mono" placeholder="role=db" value={value} onChange={(e) => onChange(e.target.value)} />
            </Field>
            <datalist id={tags}>{filters?.tag.map((f) => <option key={f.value} value={f.value} />)}</datalist>
        </>
    );
}

interface Quantity {
    n: number | undefined;
    unit: number;
}

/** In the largest unit that keeps it a short number. */
function amount(of: number, smallest: number, ...larger: number[]): Quantity {
    const unit = larger.findLast((u) => of >= u && (of / u) % 1 === 0) ?? smallest;
    return { n: of / unit, unit };
}

const total = ({ n = 0, unit }: Quantity) => Math.round(n * unit);

function Amount({
    label,
    hint,
    unitLabel,
    value,
    onChange,
    units,
}: {
    label: string;
    hint: string;
    unitLabel: string;
    value: Quantity;
    onChange: (to: Quantity) => void;
    units: readonly { value: string; label: string }[];
}) {
    return (
        <div className="grid grid-cols-[minmax(0,1fr)_auto] items-start gap-2">
            <Field label={label} hint={hint}>
                <NumberInput min={0} step="any" value={value.n} onChange={(n) => onChange({ ...value, n })} />
            </Field>
            <OptionSelect
                aria-label={unitLabel}
                className="mt-6.5"
                value={String(value.unit)}
                onChange={(unit) => onChange({ ...value, unit: Number(unit) })}
                options={units}
            />
        </div>
    );
}

/** The hosts that a check with this tag applies to now. */
function AppliesTo({ projectID, tag: typed }: { projectID: string; tag: string }) {
    const t = useT();
    const tag = useDebouncedValue(typed, 300);
    const { data, error, refetch } = useQuery({
        queryKey: [...qk.backupChecks(projectID), "preview", tag],
        queryFn: () => previewBackupCheck(projectID, tag),
    });
    if (error) return <InlineError error={error} onRetry={refetch} />;
    if (!data) return <p className="min-h-5 text-sm text-text-secondary">…</p>;
    const { hosts_total: count } = data;
    if (count === 0) return <Alert tone="warning">{t("backups:form.noHost")}</Alert>;
    const names = data.hosts.slice(0, NAMED).map((h) => h.hostname || h.host_id);
    const more = count - names.length;
    return (
        <Alert data-testid="backup-check-hosts">
            {more > 0
                ? t("backups:form.appliesMore", { count, hosts: names.join(", "), more })
                : t("backups:form.applies", { count, hosts: listWords(names) })}
        </Alert>
    );
}
