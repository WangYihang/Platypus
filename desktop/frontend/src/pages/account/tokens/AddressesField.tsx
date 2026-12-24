import { useState } from "react";
import { RadioGroup } from "radix-ui";

import RadioLine from "@/components/RadioLine";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { useT } from "@/i18n";
import type { AccessSeen } from "@/lib/api";

interface Props {
    /** Undefined for anywhere. */
    value: string[] | undefined;
    onChange: (value: string[] | undefined) => void;
    /** The user's own address as the server sees it, once that is known. */
    seen: AccessSeen | undefined;
}

const entries = (text: string) => text.split(/[\s,;]+/).filter(Boolean);

// AddressesField is where a token may be used from. The server says which
// line is no address.
export default function AddressesField({ value, onChange, seen }: Props) {
    const t = useT();
    // As it is typed, with its empty lines.
    const [text, setText] = useState(() => (value ?? []).join("\n"));
    const write = (next: string) => {
        setText(next);
        onChange(entries(next));
    };
    return (
        <fieldset className="grid gap-2">
            <legend className="mb-2 text-sm font-medium">{t("account:tokens.from.title")}</legend>
            <RadioGroup.Root
                aria-label={t("account:tokens.from.title")}
                value={value ? "some" : "any"}
                onValueChange={(v) => onChange(v === "some" ? entries(text) : undefined)}
                className="grid gap-2"
            >
                <RadioLine value="any">{t("account:tokens.from.any")}</RadioLine>
                <RadioLine value="some">{t("account:tokens.from.some")}</RadioLine>
            </RadioGroup.Root>
            {value && (
                <div className="ml-6 grid gap-2">
                    <Textarea
                        aria-label={t("account:tokens.from.list")}
                        placeholder={"203.0.113.0/24\n2001:db8::/32"} // i18n-ignore: addresses
                        rows={3}
                        spellCheck={false}
                        className="font-mono"
                        value={text}
                        onChange={(e) => write(e.target.value)}
                    />
                    {seen && (
                        <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-text-secondary">
                            <span>{t("account:tokens.from.seen", { address: seen.seen_address })}</span>
                            {!value.includes(seen.seen_range) && (
                                <Button type="button" size="xs" variant="outline" onClick={() => write([...entries(text), seen.seen_range].join("\n"))}>
                                    {t("account:tokens.from.add", { range: seen.seen_range })}
                                </Button>
                            )}
                        </div>
                    )}
                </div>
            )}
        </fieldset>
    );
}
