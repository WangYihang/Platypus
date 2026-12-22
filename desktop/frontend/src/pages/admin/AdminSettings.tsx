import { useCallback, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Loader2, RotateCcw } from "lucide-react";
import { toast } from "sonner";
import { humanizeError } from "../../lib/humanizeError";
import { leafText } from "@/lib/displayValue";
import { useOnValueChange } from "@/lib/useOnValueChange";
import { qk } from "@/lib/queryKeys";

import Card from "../../components/Card";
import EmptyState from "../../components/EmptyState";
import PageShell from "../../components/PageShell";
import StatusPill from "../../components/StatusPill";
import { font, palette, radius, space } from "../../layout/theme";
import {
    SettingDescriptor,
    listSettings,
    resetSetting,
    updateSetting,
} from "../../lib/api";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";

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
};

const SOURCE_TONE: Record<SettingDescriptor["source"], "danger" | "info" | "neutral"> = {
    db: "info",
    yaml: "neutral",
    default: "neutral",
};

// formValueFor produces the string form-value for an input, given the
// effective typed value. We use strings throughout the form state; the
// submit path parses them back to the right type before sending.
// string_list values are rendered newline-separated so a <textarea>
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
    const descs = settingsQuery.isPending ? null : settingsQuery.data ?? null;
    const loading = settingsQuery.isFetching;
    const error = settingsQuery.error ? String(settingsQuery.error) : null;

    // Seeded, not derived: the operator edits these, so they have to
    // be written once per arrival rather than recomputed each render.
    useOnValueChange(settingsQuery.data, (rows) => {
        if (rows) setDraft(Object.fromEntries(rows.map((d) => [d.key, formValueFor(d)])));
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
            bodyPadding={4}
            bodyStyle={{
                display: "flex",
                flexDirection: "column",
                gap: space[4],
                background: palette.main,
            }}
        >

            {loading && descs === null && (
                <div style={{ display: "flex", justifyContent: "center", padding: space[6] }}>
                    <Loader2 className="size-5 animate-spin text-text-muted" />
                </div>
            )}

            {error && (
                <EmptyState
                    title="Couldn't load settings"
                    description={error}
                    action={
                        <Button variant="outline" onClick={refresh}>
                            Retry
                        </Button>
                    }
                />
            )}

            {descs && sections.map(({ id, title, rows }) => (
                <Card key={id}>
                    <div
                        style={{
                            display: "flex",
                            alignItems: "center",
                            justifyContent: "space-between",
                            marginBottom: space[3],
                        }}
                    >
                        <h2
                            style={{
                                fontSize: font.size.base,
                                fontWeight: 600,
                                color: palette.textPrimary,
                                margin: 0,
                            }}
                        >
                            {title}
                        </h2>
                        <Button
                            size="sm"
                            disabled={saving !== null}
                            onClick={() => handleSave(id, rows)}
                        >
                            {saving === id ? (
                                <>
                                    <Loader2 className="size-3 animate-spin" />
                                    Saving
                                </>
                            ) : (
                                "Save"
                            )}
                        </Button>
                    </div>

                    <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
                        {rows.map((d) => (
                            <AdminSettingRow
                                key={d.key}
                                d={d}
                                value={draft[d.key] ?? formValueFor(d)}
                                onChange={(v) =>
                                    setDraft((prev) => ({ ...prev, [d.key]: v }))
                                }
                                onReset={() => handleReset(d)}
                                disabled={saving !== null}
                            />
                        ))}
                    </div>
                </Card>
            ))}
        </PageShell>
    );
}

// AdminSettingRow is the admin-server-config row shape: label +
// source-tone pill + description + key/default text + control +
// reset button. Distinct from `components/SettingRow.tsx` (the
// browser-local Preferences row) because admin settings carry more
// metadata per row (where the value came from, the canonical key,
// the default that "Reset" returns to). Forcing both onto one
// primitive would bloat both call sites.
interface AdminSettingRowProps {
    d: SettingDescriptor;
    value: string;
    onChange: (next: string) => void;
    onReset: () => void;
    disabled: boolean;
}

function AdminSettingRow({ d, value, onChange, onReset, disabled }: AdminSettingRowProps) {
    return (
        <div
            // One column on a phone: beside the control the text has no room.
            className="grid grid-cols-1 items-center sm:grid-cols-[minmax(0,1fr)_240px_auto]"
            data-testid={`setting-${d.key}`}
            style={{
                gap: space[3],
                padding: `${space[2]} 0`,
                borderBottom: `1px solid ${palette.border}`,
            }}
        >
            <div style={{ minWidth: 0 }}>
                <div
                    style={{
                        display: "flex",
                        alignItems: "center",
                        gap: space[2],
                        fontSize: font.size.base,
                        fontWeight: 500,
                        color: palette.textPrimary,
                    }}
                >
                    <span>{d.label}</span>
                    <StatusPill tone={SOURCE_TONE[d.source]}>{d.source}</StatusPill>
                </div>
                <div
                    style={{ fontSize: font.size.xs, color: palette.textMuted, marginTop: space[1] }}
                >
                    {d.description}
                </div>
                <div
                    style={{
                        fontSize: font.size.xs,
                        color: palette.textMuted,
                        marginTop: space[1],
                        fontFamily: font.mono,
                        overflowWrap: "anywhere",
                    }}
                >
                    {d.key} · default: {String(d.default)}
                </div>
            </div>

            <div>{renderInput(d, value, onChange, disabled)}</div>

            <Button
                variant="ghost"
                size="sm"
                className="justify-self-start"
                disabled={disabled || d.source !== "db"}
                onClick={onReset}
                title={d.source === "db" ? "Reset to default" : "No override to reset"}
            >
                <RotateCcw className="size-3.5" />
            </Button>
        </div>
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
                disabled={disabled}
                value={value}
                onChange={(e) => onChange(e.target.value)}
            />
        );
    }
    if (d.type === "string_list") {
        return (
            <textarea
                disabled={disabled}
                value={value}
                onChange={(e) => onChange(e.target.value)}
                rows={Math.max(2, (value.match(/\n/g)?.length ?? 0) + 1)}
                placeholder={"one per line\nhost:9443"}
                style={{
                    width: "100%",
                    minHeight: 60,
                    padding: "6px 8px",
                    fontFamily: font.mono,
                    fontSize: font.size.xs,
                    border: `1px solid ${palette.border}`,
                    borderRadius: radius.sm,
                    background: palette.surface,
                    color: palette.textPrimary,
                    resize: "vertical",
                }}
            />
        );
    }
    return (
        <Input
            type="text"
            disabled={disabled}
            value={value}
            onChange={(e) => onChange(e.target.value)}
        />
    );
}
