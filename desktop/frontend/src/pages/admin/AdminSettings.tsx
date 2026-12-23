import { useCallback, useMemo, useState } from "react";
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

import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { Badge } from "@/components/ui/badge";
import StateView from "@/components/StateView";
import SettingRow from "@/components/SettingRow";

// Section order on the page. Anything outside this list appears at the
// end under "Other".
const SECTION_ORDER = ["auth", "distributor", "mesh", "audit"] as const;

const SECTION_TITLES: Record<string, string> = {
    auth: "Authentication",
    distributor: "Agent distributor",
    mesh: "Mesh overlay",
    audit: "Audit log",
    plugins: "Plugins",
    recordings: "Terminal recordings",
    tunnels: "Port forwarding",
};

const SOURCE_TONE: Record<SettingDescriptor["source"], "danger" | "info" | "neutral"> = {
    db: "info",
    yaml: "neutral",
    default: "neutral",
};

// formValueFor produces the string form-value for an input, given the
// effective typed value. We use strings throughout the form state; the
// submit path parses them back to the right type before sending.
// string_list values are rendered newline-separated so a <Textarea>
// stays simple ("one peer per line").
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
            return { ok: false, error: "must be true or false" };
        case "duration_seconds":
        case "int": {
            const n = Number(raw);
            if (!Number.isFinite(n) || !Number.isInteger(n)) {
                return { ok: false, error: "must be an integer" };
            }
            if (d.type === "duration_seconds" && n <= 0) {
                return { ok: false, error: "must be > 0 seconds" };
            }
            return { ok: true, value: n };
        }
        case "string":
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
            return { ok: false, error: `unknown type ${String(unhandled)}` };
        }
    }
}

// AdminSettings is the /admin/settings page — admin-only runtime
// policy knobs backed by internal/settings.Registry. Each section
// card renders as an independent form; Save writes just that
// section's dirty rows via PUT /api/v1/admin/settings/:key, Reset
// clears the DB override for one row via DELETE.
export default function AdminSettings() {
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

    // Seeded, not derived: the operator edits these, so they have to
    // be written once per arrival rather than recomputed each render.
    // What is typed and not saved yet stays.
    useOnValueChange(settingsQuery.data, (rows, before) => {
        if (!rows) return;
        const was = new Map(before?.map((d) => [d.key, formValueFor(d)]));
        setDraft((typed) =>
            Object.fromEntries(
                rows.map((d) => {
                    const edited = d.key in typed && typed[d.key] !== was.get(d.key);
                    return [d.key, edited ? typed[d.key] : formValueFor(d)];
                }),
            ),
        );
    });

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
            title: SECTION_TITLES[s] ?? s,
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
                    errors.push(`${d.label}: ${parsed.error}`);
                    continue;
                }
                try {
                    await updateSetting(d.key, parsed.value);
                } catch (e) {
                    errors.push(`${d.label}: ${humanizeError(e)}`);
                }
            }
            if (errors.length > 0) {
                toast.error(errors.join("\n"));
            } else {
                toast.success(`Saved ${SECTION_TITLES[section] ?? section}`);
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
            toast.success(`Reset ${d.label}`);
            await refresh();
        } catch (e) {
            toast.error(`reset: ${humanizeError(e)}`);
        }
    }

    return (
        <PageShell
            title="Server settings"
            subtitle="Runtime policy knobs. Changes take effect immediately — no restart needed."
        >
            {!descs && (
                <StateView
                    state="loading"
                    what="settings"
                    error={settingsQuery.error}
                    onRetry={refresh}
                />
            )}
            {sections.map(({ id, title, rows }) => (
                <Card
                    key={id}
                    header={title}
                    actions={
                        <Button
                            size="sm"
                            loading={saving === id}
                            disabled={saving !== null}
                            onClick={() => void handleSave(id, rows)}
                        >
                            Save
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
    return (
        <SettingRow
            data-testid={`setting-${d.key}`}
            htmlFor={d.key}
            borderless={last}
            label={
                <span className="flex items-center gap-2">
                    {d.label}
                    <Badge tone={SOURCE_TONE[d.source]}>{d.source}</Badge>
                </span>
            }
            description={
                <>
                    {d.description}
                    <span className="mt-1 block font-mono wrap-anywhere">
                        {d.key} · default: {String(d.default)}
                    </span>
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
                    aria-label={`Reset ${d.label}`}
                    title={d.source === "db" ? "Reset to default" : "No override to reset"}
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
    if (d.type === "string_list") {
        return (
            <Textarea
                id={d.key}
                disabled={disabled}
                value={value}
                onChange={(e) => onChange(e.target.value)}
                rows={Math.max(2, (value.match(/\n/g)?.length ?? 0) + 1)}
                placeholder={"one per line\nhost:9443"}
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
