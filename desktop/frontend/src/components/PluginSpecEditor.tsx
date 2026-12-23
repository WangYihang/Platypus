import { useMemo } from "react";

import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { font, palette, space } from "../layout/theme";

import { MarketplacePlugin } from "../lib/api";
import SchemaForm, { JSONSchema, SchemaValue } from "./SchemaForm";
import { useT } from "@/i18n";

/**
 * PluginSpecDraft is the editor's controlled value. Exact fields
 * mirror the wire-side PluginSpec — the parent passes it straight
 * to the wizard's plugin_specs[] array on save.
 */
export interface PluginSpecDraft {
    plugin_id: string;
    version?: string;
    granted_capabilities?: string[];
    config_overrides?: Record<string, SchemaValue>;
    schema_version?: number;
}

interface Props {
    plugin: MarketplacePlugin;
    value: PluginSpecDraft;
    onChange: (next: PluginSpecDraft) => void;
}

// PluginSpecEditor edits one plugin deployment: the capabilities granted, none
// at first, and the configuration, if the manifest has a schema for it.
export default function PluginSpecEditor({
    plugin,
    value,
    onChange,
}: Props) {
    const schema = plugin.config_schema as JSONSchema | undefined;
    const secretFields = plugin.config_secret_fields ?? [];
    const grants = value.granted_capabilities ?? [];

    const overrides = useMemo<Record<string, SchemaValue>>(
        () => value.config_overrides ?? {},
        [value.config_overrides],
    );

    return (
        <div className="space-y-4">
            <CapabilitiesSection
                declared={plugin.capabilities ?? []}
                granted={grants}
                onChange={(next) =>
                    onChange({ ...value, granted_capabilities: next })
                }
            />
            {schema && (
                <ConfigSection
                    schema={schema}
                    schemaVersion={plugin.config_schema_version}
                    secretFields={secretFields}
                    value={overrides}
                    onChange={(next) =>
                        onChange({
                            ...value,
                            config_overrides: next,
                            // The version that the form was made from.
                            schema_version: plugin.config_schema_version,
                        })
                    }
                />
            )}
        </div>
    );
}

function CapabilitiesSection({
    declared,
    granted,
    onChange,
}: {
    declared: string[];
    granted: string[];
    onChange: (next: string[]) => void;
}) {
    const t = useT();
    if (declared.length === 0) {
        return null;
    }
    const grantedSet = new Set(granted);
    return (
        <div className="space-y-2">
            <SectionHeader title={t("plugins:capabilities")} />
            <div
                style={{
                    fontSize: font.size.xs,
                    color: palette.textMuted,
                }}
            >
                {t("plugins:spec.capabilitiesNote")}
            </div>
            <div className="space-y-1">
                {declared.map((cap) => {
                    const id = `pse-cap-${cap}`;
                    return (
                        <div
                            key={cap}
                            style={{
                                display: "flex",
                                alignItems: "center",
                                gap: space[2],
                            }}
                        >
                            <Checkbox
                                id={id}
                                checked={grantedSet.has(cap)}
                                onCheckedChange={(c) => {
                                    const next = new Set(grantedSet);
                                    if (c) next.add(cap);
                                    else next.delete(cap);
                                    onChange(
                                        declared.filter((d) => next.has(d)),
                                    );
                                }}
                            />
                            <Label
                                htmlFor={id}
                                style={{
                                    fontSize: font.size.xs,
                                    fontFamily: font.mono,
                                    color: palette.textPrimary,
                                }}
                            >
                                {cap}
                            </Label>
                        </div>
                    );
                })}
            </div>
        </div>
    );
}

function ConfigSection({
    schema,
    schemaVersion,
    secretFields,
    value,
    onChange,
}: {
    schema: JSONSchema;
    schemaVersion: number | undefined;
    secretFields: string[];
    value: Record<string, SchemaValue>;
    onChange: (next: Record<string, SchemaValue>) => void;
}) {
    const t = useT();
    return (
        <div className="space-y-2">
            <SectionHeader title={t("plugins:spec.configuration")} />
            <SchemaForm
                schema={schema}
                value={value}
                onChange={onChange}
                secretFields={secretFields}
            />
            {schemaVersion !== undefined && (
                <div
                    style={{
                        fontSize: font.size.xs,
                        color: palette.textMuted,
                    }}
                >
                    {t("plugins:spec.pinned", { version: schemaVersion })}
                </div>
            )}
        </div>
    );
}

function SectionHeader({ title }: { title: string }) {
    return (
        <div
            style={{
                fontSize: font.size.xs,
                color: palette.textMuted,
                textTransform: "uppercase",
                letterSpacing: 0.4,
            }}
        >
            {title}
        </div>
    );
}
