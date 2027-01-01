import { useCallback, useEffect, useMemo, useState } from "react";
import { useLocation } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { RotateCcw } from "lucide-react";
import { toast } from "sonner";
import { humanizeError } from "../../lib/humanizeError";
import { leafText } from "@/lib/displayValue";
import { useOnValueChange } from "@/lib/useOnValueChange";
import { qk } from "@/lib/queryKeys";

import Card from "../../components/Card";
import PageShell from "../../components/PageShell";
import {
    SettingDescriptor,
    listSettings,
    resetSetting,
    updateSetting,
} from "../../lib/api";

import { useUnsaved } from "@/components/unsaved";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { Badge } from "@/components/ui/badge";
import StateView from "@/components/StateView";
import OptionSelect from "@/components/OptionSelect";
import SettingRow from "@/components/SettingRow";

import UsageStatisticsCard from "@/pages/usageStatistics/UsageStatisticsCard";
import OldRecordings from "./settings/OldRecordings";
import WhoIsWithout from "./settings/WhoIsWithout";
import { t, translated, useT, word } from "@/i18n";

// Section order on the page. Anything outside this list appears at the
// end under "Other".
const SECTION_ORDER = ["server", "auth", "distributor", "audit"] as const;

const SECOND_FACTOR = "auth.require_second_factor";
const RECORDINGS_DAYS = "recordings.retention_days";

const labelOf = (d: SettingDescriptor) => translated("admin:settings.label", d.key, d.label);

const SOURCE_TONE: Record<SettingDescriptor["source"], "danger" | "info" | "neutral"> = {
    db: "info",
    yaml: "neutral",
    default: "neutral",
};

// formValueFor produces the string form-value for an input, given the
// effective typed value. We use strings throughout the form state; the
// submit path parses them back to the right type before sending.
// string_list values are rendered newline-separated so a <Textarea>
// stays simple ("one per line").
function formValueFor(d: SettingDescriptor): string {
    if (d.effective === undefined || d.effective === null) return "";
    if (d.type === "string_list") {
        if (Array.isArray(d.effective)) return (d.effective as string[]).join("\n");
        return "";
    }
    // `effective` is unknown by design: it mirrors whatever JSON the
    // server has for this key.
    return leafText(d.effective);
}

// parseFormValue converts a form string back to the JSON-typed value
// the server expects. Returns { ok, value, error } so validation
// errors surface inline.
function parseFormValue(
    d: SettingDescriptor,
    raw: string,
): { ok: true; value: unknown } | { ok: false; error: string } {
    switch (d.type) {
        case "bool":
            if (raw === "true") return { ok: true, value: true };
            if (raw === "false") return { ok: true, value: false };
            return { ok: false, error: t("admin:settings.error.bool") };
        case "duration_seconds":
        case "int": {
            const n = Number(raw);
            if (!Number.isFinite(n) || !Number.isInteger(n)) {
                return { ok: false, error: t("admin:settings.error.int") };
            }
            if (d.type === "duration_seconds" && n <= 0) {
                return { ok: false, error: t("admin:settings.error.seconds") };
            }
            return { ok: true, value: n };
        }
        case "string":
        case "choice":
            return { ok: true, value: raw };
        case "string_list": {
            const items = raw
                .split("\n")
                .map((s) => s.trim())
                .filter((s) => s !== "");
            return { ok: true, value: items };
        }
        default: {
            // Every SettingType is handled above, so `d.type` is never
            // here — which is why interpolating it directly tripped
            // restrict-template-expressions. The branch still earns its
            // keep at runtime: a newer server can send a type this
            // build has never heard of.
            const unhandled: never = d.type;
            return { ok: false, error: t("admin:settings.error.type", { type: String(unhandled) }) };
        }
    }
}

/** A choice is made again with one click, and this page itself leads away from one:
 *  who asks for a second factor needs one first. */
const isTyped = (d: SettingDescriptor) => d.type !== "bool" && d.type !== "choice";

// AdminSettings is the /admin/settings page — admin-only runtime
// policy knobs backed by internal/settings.Registry. Each section
// card renders as an independent form; Save writes just that
// section's dirty rows via PUT /api/v1/admin/settings/:key, Reset
// clears the DB override for one row via DELETE.
export default function AdminSettings() {
    const t = useT();
    // Per-key in-progress string values. Seeded from descs, updated
    // on each input change, diffed against descs on Save.
    const [draft, setDraft] = useState<Record<string, string>>({});
    const [saving, setSaving] = useState<string | null>(null); // section being saved

    // The fetch is a query; the draft is state seeded from it. Those
    // are two different things and used to share one hand-rolled
    // effect — which meant the draft could only ever be re-seeded by
    // re-running the whole fetch.
    const settingsQuery = useQuery({
        queryKey: qk.adminSettings(),
        queryFn: listSettings,
        refetchOnWindowFocus: false,
    });
    const descs = settingsQuery.data ?? null;

    // #auth.min_password_length leads to that setting.
    const { hash } = useLocation();
    const loaded = !!descs;
    useEffect(() => {
        const control = loaded && hash ? document.getElementById(hash.slice(1)) : null;
        control?.scrollIntoView({ block: "center" });
        control?.focus({ preventScroll: true });
    }, [loaded, hash]);

    // Seeded, not derived: the operator edits these, so they have to
    // be written once per arrival rather than recomputed each render.
    // What is typed and not saved yet stays.
    useOnValueChange(settingsQuery.data, (rows, before) => {
        if (!rows) return;
        const was = new Map(before?.map((d) => [d.key, formValueFor(d)]));
        setDraft((typed) =>
            Object.fromEntries(
                rows.map((d) => {
                    const now = typed[d.key];
                    return [d.key, now !== undefined && now !== was.get(d.key) ? now : formValueFor(d)];
                }),
            ),
        );
    });

    useUnsaved(!!descs?.some((d) => isTyped(d) && (draft[d.key] ?? formValueFor(d)) !== formValueFor(d)));

    const refresh = useCallback(async () => {
        await settingsQuery.refetch();
    }, [settingsQuery]);

    const sections = useMemo(() => {
        if (!descs) return [];
        const bySection = new Map<string, SettingDescriptor[]>();
        for (const d of descs) {
            const arr = bySection.get(d.section) ?? [];
            arr.push(d);
            bySection.set(d.section, arr);
        }
        const ordered = [...SECTION_ORDER].filter((s) => bySection.has(s));
        const extras = [...bySection.keys()].filter(
            (s) => !SECTION_ORDER.includes(s as (typeof SECTION_ORDER)[number]),
        );
        return [...ordered, ...extras].map((s) => ({
            id: s,
            rows: bySection.get(s) ?? [],
        }));
    }, [descs]);

    async function handleSave(section: string, rows: SettingDescriptor[]) {
        setSaving(section);
        try {
            const errors: string[] = [];
            for (const d of rows) {
                const before = formValueFor(d);
                const after = draft[d.key] ?? before;
                if (after === before) continue;
                const parsed = parseFormValue(d, after);
                if (!parsed.ok) {
                    errors.push(t("admin:settings.error.of", { setting: labelOf(d), error: parsed.error }));
                    continue;
                }
                try {
                    await updateSetting(d.key, parsed.value);
                } catch (e) {
                    errors.push(t("admin:settings.error.of", { setting: labelOf(d), error: humanizeError(e) }));
                }
            }
            if (errors.length > 0) {
                toast.error(errors.join("\n"));
            } else {
                toast.success(t("admin:settings.saved", { section: word("admin:settings.section", section) }));
            }
            await refresh();
        } finally {
            setSaving(null);
        }
    }

    async function handleReset(d: SettingDescriptor) {
        try {
            await resetSetting(d.key);
            setDraft((prev) => ({ ...prev, [d.key]: formValueFor(d) }));
            toast.success(t("admin:settings.wasReset", { setting: labelOf(d) }));
            await refresh();
        } catch (e) {
            toast.error(t("admin:settings.error.reset", { error: humanizeError(e) }));
        }
    }

    return (
        <PageShell
            title={t("layout:nav.serverSettings")}
            subtitle={t("admin:settings.subtitle")}
        >
            {!descs && (
                <StateView
                    state="loading"
                    what={t("admin:settings.what")}
                    error={settingsQuery.error}
                    onRetry={refresh}
                />
            )}
            {sections.map(({ id, rows }) => (
                <Card
                    key={id}
                    header={word("admin:settings.section", id)}
                    actions={
                        <Button
                            size="sm"
                            loading={saving === id}
                            disabled={saving !== null}
                            onClick={() => void handleSave(id, rows)}
                        >
                            {t("common:actions.save")}
                        </Button>
                    }
                >
                    {rows.map((d, i) => (
                        <AdminSettingRow
                            key={d.key}
                            d={d}
                            value={draft[d.key] ?? formValueFor(d)}
                            onChange={(v) => setDraft((prev) => ({ ...prev, [d.key]: v }))}
                            onReset={() => void handleReset(d)}
                            disabled={saving !== null}
                            last={i === rows.length - 1}
                        />
                    ))}
                </Card>
            ))}
            {descs && <UsageStatisticsCard />}
        </PageShell>
    );
}

interface AdminSettingRowProps {
    d: SettingDescriptor;
    value: string;
    onChange: (next: string) => void;
    onReset: () => void;
    disabled: boolean;
    last: boolean;
}

// AdminSettingRow fills a SettingRow with what a server setting has: where
// the value came from, its key and default, and a reset.
function AdminSettingRow({ d, value, onChange, onReset, disabled, last }: AdminSettingRowProps) {
    const t = useT();
    return (
        <SettingRow
            data-testid={`setting-${d.key}`}
            htmlFor={d.key}
            borderless={last}
            label={
                <span className="flex items-center gap-2">
                    {labelOf(d)}
                    <Badge tone={SOURCE_TONE[d.source]}>{word("admin:settings.source", d.source)}</Badge>
                </span>
            }
            description={
                <>
                    {translated("admin:settings.description", d.key, d.description)}
                    <span className="mt-1 block font-mono wrap-anywhere">
                        {t("admin:settings.keyAndDefault", { key: d.key, value: String(d.default) || "—" })}
                    </span>
                    {d.key === SECOND_FACTOR && value !== formValueFor(d) && <WhoIsWithout chosen={value} />}
                    {d.key === RECORDINGS_DAYS && value !== formValueFor(d) && <OldRecordings chosen={value} saved={formValueFor(d)} />}
                </>
            }
        >
            <div className="flex items-center gap-2">
                <div className="w-60">{renderInput(d, value, onChange, disabled)}</div>
                <Button
                    variant="ghost"
                    size="icon-sm"
                    disabled={disabled || d.source !== "db"}
                    onClick={onReset}
                    aria-label={t("admin:settings.reset", { setting: labelOf(d) })}
                    title={d.source === "db" ? t("admin:settings.toDefault") : t("admin:settings.isDefault")}
                >
                    <RotateCcw />
                </Button>
            </div>
        </SettingRow>
    );
}

function renderInput(
    d: SettingDescriptor,
    value: string,
    onChange: (next: string) => void,
    disabled: boolean,
) {
    if (d.type === "bool") {
        return (
            <Switch
                checked={value === "true"}
                id={d.key}
                disabled={disabled}
                onCheckedChange={(v) => onChange(v ? "true" : "false")}
            />
        );
    }
    if (d.type === "duration_seconds" || d.type === "int") {
        return (
            <Input
                type="number"
                inputMode="numeric"
                id={d.key}
                disabled={disabled}
                value={value}
                onChange={(e) => onChange(e.target.value)}
            />
        );
    }
    if (d.type === "choice") {
        return (
            <OptionSelect
                id={d.key}
                className="w-full"
                disabled={disabled}
                value={value}
                onChange={onChange}
                options={(d.options ?? []).map((o) => ({ value: o, label: word("admin:settings.option", o) }))}
            />
        );
    }
    if (d.type === "string_list") {
        return (
            <Textarea
                id={d.key}
                disabled={disabled}
                value={value}
                onChange={(e) => onChange(e.target.value)}
                rows={Math.max(2, (value.match(/\n/g)?.length ?? 0) + 1)}
                placeholder={t("admin:settings.onePerLine")}
                className="font-mono text-xs"
            />
        );
    }
    return (
        <Input
            id={d.key}
            type="text"
            disabled={disabled}
            value={value}
            onChange={(e) => onChange(e.target.value)}
        />
    );
}
