import { type ReactNode, useMemo, useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { leafText } from "@/lib/displayValue";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Checkbox } from "@/components/ui/checkbox";
import { Textarea } from "@/components/ui/textarea";
import { space } from "../layout/theme";
import OptionSelect from "@/components/OptionSelect";
import { useT } from "@/i18n";

// JSON-Schema-driven form for plugin config: a top-level object of strings,
// numbers, booleans and arrays of them. Any other schema gets a field for raw
// JSON. The form does not check the values against the schema. The server does,
// for the settings of an installed plugin.

export type SchemaValue = unknown;

export interface JSONSchema {
    type?: string | string[];
    properties?: Record<string, JSONSchema>;
    required?: string[];
    description?: string;
    default?: SchemaValue;
    items?: JSONSchema;
    enum?: SchemaValue[];
    minimum?: number;
    maximum?: number;
    minLength?: number;
    maxLength?: number;
    // Anything below makes the schema too complex for the
    // structured renderer; we fall back to raw JSON.
    oneOf?: JSONSchema[];
    anyOf?: JSONSchema[];
    allOf?: JSONSchema[];
    $ref?: string;
    [key: string]: unknown;
}

interface Props {
    schema: JSONSchema;
    value: Record<string, SchemaValue>;
    onChange: (next: Record<string, SchemaValue>) => void;
    /** JSON Pointer paths the manifest marked sensitive. */
    secretFields: string[];
    /** The input for one of them. Without it the input is masked, and the form says
     *  that the value is stored in clear. */
    secretInput?: (field: SecretInputProps) => ReactNode;
}

export interface SecretInputProps {
    id: string;
    value: SchemaValue;
    onChange: (v: SchemaValue) => void;
}

// SchemaForm is the entry point. Decides between the structured
// renderer and the raw-JSON fallback based on schema complexity,
// then walks the property tree.
export default function SchemaForm({
    schema,
    value,
    onChange,
    secretFields,
    secretInput,
}: Props) {
    const t = useT();
    const isComplex = useMemo(() => isSchemaComplex(schema), [schema]);
    if (isComplex) {
        return (
            <div className="space-y-1">
                <RawJSONFallback value={value} onChange={onChange} />
                {!secretInput && secretFields.length > 0 && <StoredInClear />}
                {secretInput &&
                    secretFields.map((path) => (
                        <div key={path} className="space-y-1 pt-2">
                            <Label htmlFor={`schema-form-input-${path}`} className="font-mono">{path}</Label>
                            {secretInput({
                                id: `schema-form-input-${path}`,
                                value: valueAt(value, path),
                                onChange: (v) => onChange(withValueAt(value, path, v)),
                            })}
                        </div>
                    ))}
            </div>
        );
    }
    return (
        <div className="space-y-3">
            {Object.entries(schema.properties ?? {}).map(([key, prop]) => {
                const path = "/" + escapePtrToken(key);
                const isRequired = (schema.required ?? []).includes(key);
                const isSecret = secretFields.includes(path);
                const fieldValue = (value ?? {})[key];
                return (
                    <div key={key} data-testid={`schema-form-field-${key}`} className="space-y-1">
                        <Label htmlFor={`schema-form-input-${key}`}>
                            {prop.description ?? key}
                            {isRequired && (
                                <span className="text-danger" aria-label={t("plugins:form.required")}>
                                    *
                                </span>
                            )}
                        </Label>
                        {isSecret && secretInput ? (
                            secretInput({ id: `schema-form-input-${key}`, value: fieldValue, onChange: (v) => onChange({ ...value, [key]: v }) })
                        ) : (
                            <LeafField
                                id={`schema-form-input-${key}`}
                                schema={prop}
                                value={fieldValue}
                                onChange={(v) => onChange({ ...value, [key]: v })}
                                fieldKey={key}
                                masked={isSecret}
                            />
                        )}
                        {isSecret && !secretInput && <StoredInClear />}
                    </div>
                );
            })}
        </div>
    );
}

function StoredInClear() {
    return <p className="text-xs text-muted-foreground">{useT()("plugins:form.storedInClear")}</p>;
}

// LeafField renders the input for the schema's type, a text input for an
// unknown one.
function LeafField({
    id,
    schema,
    value,
    onChange,
    fieldKey,
    masked,
}: {
    id: string;
    schema: JSONSchema;
    value: SchemaValue;
    onChange: (v: SchemaValue) => void;
    fieldKey: string;
    masked: boolean;
}) {
    const typ = Array.isArray(schema.type) ? schema.type[0] : schema.type;

    if (typ === "boolean") {
        return (
            <Checkbox
                id={id}
                checked={Boolean(value ?? schema.default ?? false)}
                onCheckedChange={(c) => onChange(Boolean(c))}
            />
        );
    }
    if (typ === "integer" || typ === "number") {
        return (
            <Input
                id={id}
                type="number"
                value={
                    value === undefined || value === null
                        ? ""
                        : leafText(value)
                }
                onChange={(e) => {
                    const raw = e.target.value;
                    if (raw === "") {
                        onChange(undefined);
                        return;
                    }
                    const n = typ === "integer" ? parseInt(raw, 10) : parseFloat(raw);
                    if (!Number.isNaN(n)) onChange(n);
                }}
                min={schema.minimum}
                max={schema.maximum}
            />
        );
    }
    if (typ === "array") {
        return (
            <ArrayField
                schema={schema}
                value={Array.isArray(value) ? value : []}
                onChange={onChange}
                fieldKey={fieldKey}
            />
        );
    }
    // Default: string. enum becomes a select.
    if (Array.isArray(schema.enum) && schema.enum.length > 0) {
        return (
            <OptionSelect
                id={id}
                value={leafText(value ?? schema.default ?? "")}
                onChange={onChange}
                options={schema.enum.map(String)}
            />
        );
    }
    return <TextField id={id} schema={schema} value={value} onChange={onChange} masked={masked} />;
}

function TextField({ id, schema, value, onChange, masked }: { id: string; schema: JSONSchema; value: SchemaValue; onChange: (v: SchemaValue) => void; masked: boolean }) {
    return (
        <Input
            id={id}
            type={masked ? "password" : "text"}
            autoComplete={masked ? "off" : undefined}
            value={typeof value === "string" ? value : ""}
            onChange={(e) => onChange(e.target.value)}
            minLength={schema.minLength}
            maxLength={schema.maxLength}
        />
    );
}

// ArrayField renders an array of primitives as a dynamic list with
// add / remove buttons. Arrays of objects are out of scope for the
// structured renderer (they'd need the 2-level rule waiver) and
// drop into the raw-JSON fallback at the parent level.
function ArrayField({
    schema,
    value,
    onChange,
    fieldKey,
}: {
    schema: JSONSchema;
    value: SchemaValue[];
    onChange: (v: SchemaValue[]) => void;
    fieldKey: string;
}) {
    const t = useT();
    const itemSchema = schema.items ?? { type: "string" };
    return (
        <div className="space-y-1">
            {value.map((item, i) => (
                <div
                    key={i}
                    style={{
                        display: "flex",
                        gap: space[1],
                        alignItems: "center",
                    }}
                >
                    <Input
                        type="text"
                        value={leafText(item ?? "")}
                        onChange={(e) => {
                            const next = [...value];
                            next[i] = coerceLeaf(itemSchema, e.target.value);
                            onChange(next);
                        }}
                    />
                    <Button
                        variant="ghost"
                        size="icon-sm"
                        onClick={() => {
                            const next = value.filter((_, j) => j !== i);
                            onChange(next);
                        }}
                        aria-label={t("plugins:form.removeItem", { n: i + 1 })}
                    >
                        <Trash2 className="size-3.5" />
                    </Button>
                </div>
            ))}
            <Button
                variant="outline"
                size="sm"
                onClick={() => onChange([...value, defaultLeaf(itemSchema)])}
                data-testid={`schema-form-add-${fieldKey}`}
            >
                <Plus className="size-3.5" />
                {t("common:actions.add")}
            </Button>
        </div>
    );
}

// RawJSONFallback is shown whenever the schema's complexity
// outruns the structured renderer. Text that is no JSON object stays in
// the field, which keeps a <form> around it from being sent.
function RawJSONFallback({
    value,
    onChange,
}: {
    value: Record<string, SchemaValue>;
    onChange: (v: Record<string, SchemaValue>) => void;
}) {
    const t = useT();
    // What was typed, and the value it stands for.
    const [typed, setTyped] = useState<{ text: string; value: unknown }>();
    const mine = typed && typed.value === value;
    return (
        <Textarea
            data-testid="schema-form-raw-json"
            aria-label={t("plugins:form.raw")}
            rows={8}
            className="font-mono text-xs"
            value={mine ? typed.text : JSON.stringify(value ?? {}, null, 2)}
            onChange={(e) => {
                const text = e.target.value;
                const next = parseObject(text);
                e.target.setCustomValidity(next ? "" : t("plugins:form.notJSON"));
                setTyped({ text, value: next ?? value });
                if (next) onChange(next);
            }}
        />
    );
}

function parseObject(text: string): Record<string, SchemaValue> | undefined {
    try {
        const v: unknown = JSON.parse(text);
        return v && typeof v === "object" && !Array.isArray(v) ? (v as Record<string, SchemaValue>) : undefined;
    } catch {
        return undefined;
    }
}

// isSchemaComplex returns true when the schema reaches for
// composition keywords the structured renderer can't express.
// Used to switch into the raw-JSON fallback.
function isSchemaComplex(s: JSONSchema): boolean {
    if (s.oneOf || s.anyOf || s.allOf || s.$ref) return true;
    // Nested object types are rendered top-level only; deeper
    // nesting falls through. Authors who hit this should follow
    // the 2-level rule in CONFIG_AUTHORING.md.
    for (const v of Object.values(s.properties ?? {})) {
        if (v.type === "object" && v.properties) return true;
        if (
            v.type === "array" &&
            v.items?.type === "object" &&
            v.items.properties
        ) {
            return true;
        }
    }
    return false;
}

// coerceLeaf parses a string from a primitive-leaf input into the
// schema's expected type. Falls back to the raw string for
// unrecognised types — better than surfacing a NaN.
function coerceLeaf(s: JSONSchema, raw: string): SchemaValue {
    const typ = Array.isArray(s.type) ? s.type[0] : s.type;
    if (typ === "integer") {
        const n = parseInt(raw, 10);
        return Number.isNaN(n) ? raw : n;
    }
    if (typ === "number") {
        const n = parseFloat(raw);
        return Number.isNaN(n) ? raw : n;
    }
    if (typ === "boolean") {
        return raw === "true";
    }
    return raw;
}

function defaultLeaf(s: JSONSchema): SchemaValue {
    const typ = Array.isArray(s.type) ? s.type[0] : s.type;
    if (typ === "integer" || typ === "number") return 0;
    if (typ === "boolean") return false;
    return "";
}

function escapePtrToken(s: string): string {
    return s.replace(/~/g, "~0").replace(/\//g, "~1");
}

const tokens = (path: string) => path.split("/").slice(1).map((k) => k.replace(/~1/g, "/").replace(/~0/g, "~"));

const isObject = (v: SchemaValue): v is Record<string, SchemaValue> => !!v && typeof v === "object" && !Array.isArray(v);

function valueAt(value: SchemaValue, path: string): SchemaValue {
    return tokens(path).reduce<SchemaValue>((v, key) => (isObject(v) ? v[key] : undefined), value);
}

// withValueAt is a copy of value with v at path, and the objects on the way.
function withValueAt(value: SchemaValue, path: string, v: SchemaValue): Record<string, SchemaValue> {
    const [key = "", ...rest] = tokens(path);
    const object = isObject(value) ? value : {};
    const below = rest.map((k) => "/" + escapePtrToken(k)).join("");
    return { ...object, [key]: below ? withValueAt(object[key], below, v) : v };
}
