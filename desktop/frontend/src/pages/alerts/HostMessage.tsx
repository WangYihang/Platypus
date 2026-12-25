import { type ReactNode, useRef } from "react";

import CheckboxLabel from "@/components/CheckboxLabel";
import Field from "@/components/Field";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import type { HostMessageSettings, HostPreview, HostTemplate } from "@/lib/api";

import HostMessagePreview from "./HostMessagePreview";
import { useHostPreview } from "./useHostPreview";
import { useT } from "@/i18n";

const MAX_TITLE = 200;
const MAX_TEXT = 4000;

interface Props {
    projectID: string;
    /** What the message depends on beside the template. */
    settings: HostMessageSettings;
    /** Undefined for the built-in message. */
    template?: HostTemplate;
    onChange: (template?: HostTemplate) => void;
    /** The switches for what the message has. */
    children: ReactNode;
}

// HostMessage is what a channel says of a host that goes online or offline,
// with a preview beside it.
export default function HostMessage({ projectID, settings, template, onChange, children }: Props) {
    const t = useT();
    const preview = useHostPreview(projectID, { ...settings, host_template: template });
    const builtIn = preview.answer?.default;
    return (
        <div className="grid gap-6 rounded-md border border-border p-3 sm:grid-cols-2">
            <div className="grid min-w-0 content-start gap-4">
                {children}
                <div className="grid gap-1">
                    <CheckboxLabel checked={!!template} disabled={!builtIn && !template} onChange={(on) => onChange(on ? builtIn : undefined)}>
                        {t("alerts:template.own")}
                    </CheckboxLabel>
                    <p className="text-xs text-text-muted">{t("alerts:template.ownHint")}</p>
                </div>
                {template && <Template value={template} builtIn={builtIn} fields={preview.answer?.fields ?? []} onChange={onChange} />}
            </div>
            <HostMessagePreview projectID={projectID} preview={preview} />
        </div>
    );
}

type FieldName = HostPreview["fields"][number];

// The fields that most messages have come first.
// i18n-ignore: names of fields
const FIRST: readonly FieldName[] = ["Host", "Project", "Online", "Bad", "Changes", "Before", "LastSeenText", "OfflineFor", "DiskSummary", "MemorySummary", "CPUSummary", "URL"];

const inOrder = (fields: readonly FieldName[]) => [...FIRST.filter((f) => fields.includes(f)), ...fields.filter((f) => !FIRST.includes(f))];

// Whether it is online is only of use in a condition.
const inserted = (field: FieldName) => (field === "Online" ? "{{if .Online}}{{else}}{{end}}" : `{{.${field}}}`);

function Template({ value, builtIn, fields, onChange }: { value: HostTemplate; builtIn?: HostTemplate; fields: readonly FieldName[]; onChange: (t: HostTemplate) => void }) {
    const t = useT();
    const area = useRef<HTMLTextAreaElement>(null);

    function insert(field: FieldName) {
        const el = area.current;
        if (!el) return;
        el.setRangeText(inserted(field), el.selectionStart, el.selectionEnd, "end");
        onChange({ ...value, text: el.value });
    }

    return (
        <>
            <Field label={t("alerts:template.title")}>
                <Input className="font-mono" spellCheck={false} maxLength={MAX_TITLE} value={value.title} onChange={(e) => onChange({ ...value, title: e.target.value })} />
            </Field>
            <Field label={t("alerts:template.text")} hint={t("alerts:template.textHint")}>
                <Textarea ref={area} className="max-h-96 font-mono" spellCheck={false} maxLength={MAX_TEXT} value={value.text} onChange={(e) => onChange({ ...value, text: e.target.value })} />
            </Field>
            <div className="flex flex-wrap gap-2">
                <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                        <Button type="button" size="sm" variant="outline">
                            {t("alerts:template.insert")}
                        </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="start" className="max-h-80">
                        {inOrder(fields).map((f) => (
                            <DropdownMenuItem key={f} onSelect={() => insert(f)}>
                                {t(`alerts:templateField.${f}`)}
                                <span className="ml-auto pl-4 font-mono text-xs text-text-muted">.{f}</span>
                            </DropdownMenuItem>
                        ))}
                    </DropdownMenuContent>
                </DropdownMenu>
                <Button type="button" size="sm" variant="ghost" disabled={!builtIn} onClick={() => builtIn && onChange(builtIn)}>
                    {t("alerts:template.reset")}
                </Button>
            </div>
        </>
    );
}
