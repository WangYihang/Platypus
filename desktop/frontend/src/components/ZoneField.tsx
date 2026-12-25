import { ChevronDownIcon } from "lucide-react";
import { useState } from "react";

import Field from "@/components/Field";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { useT } from "@/i18n";

export const ownZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";

// zones has the one of the browser first, and one that only the server knows.
const zones = (value: string) => [...new Set([ownZone(), value, "UTC", ...Intl.supportedValuesOf("timeZone")])];

const matches = (zone: string, text: string) => zone.toLowerCase().replaceAll("_", " ").includes(text.trim().toLowerCase().replaceAll("_", " "));

/** ZoneField chooses a time zone from a list with search. */
export default function ZoneField({ value, onChange }: { value: string; onChange: (zone: string) => void }) {
    const t = useT();
    const [open, setOpen] = useState(false);
    const choose = (zone?: string) => {
        if (!zone) return;
        onChange(zone);
        setOpen(false);
    };
    return (
        <Popover open={open} onOpenChange={setOpen}>
            <Field label={t("common:schedule.zone")}>
                <PopoverTrigger asChild>
                    <Button type="button" variant="outline" className="w-full min-w-0 justify-between px-3 font-normal">
                        <span className="truncate">{value}</span>
                        <ChevronDownIcon className="opacity-50" />
                    </Button>
                </PopoverTrigger>
            </Field>
            {/* A dialog keeps the wheel from everything outside of it. */}
            <PopoverContent align="start" aria-label={t("common:schedule.zone")} className="p-2" onWheel={(e) => e.stopPropagation()}>
                <Zones value={value} onChoose={choose} />
            </PopoverContent>
        </Popover>
    );
}

function Zones({ value, onChoose }: { value: string; onChoose: (zone?: string) => void }) {
    const t = useT();
    const [text, setText] = useState("");
    const found = zones(value).filter((zone) => matches(zone, text));
    return (
        <div className="grid gap-2">
            <Input
                aria-label={t("common:schedule.findZone")}
                placeholder={t("common:schedule.findZone")}
                className="h-8"
                value={text}
                onChange={(e) => setText(e.target.value)}
                onKeyDown={(e) => {
                    if (e.key !== "Enter") return;
                    e.preventDefault();
                    onChoose(found[0]);
                }}
            />
            <div className="grid max-h-64 overflow-y-auto">
                {found.map((zone) => (
                    <Button
                        key={zone}
                        type="button"
                        aria-pressed={zone === value}
                        variant="ghost"
                        size="sm"
                        className="justify-between gap-4 px-2 font-normal aria-pressed:font-medium"
                        onClick={() => onChoose(zone)}
                    >
                        {zone}
                        {zone === ownZone() && <span className="text-xs text-text-muted">{t("common:schedule.ownZone")}</span>}
                    </Button>
                ))}
                {found.length === 0 && <p className="px-2 py-1.5 text-xs text-text-muted">{t("common:table.nothingFound")}</p>}
            </div>
        </div>
    );
}
