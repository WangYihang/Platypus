import { useState } from "react";

import CheckboxLabel from "@/components/CheckboxLabel";
import ChoiceCard from "@/components/ChoiceCard";
import Mono from "@/components/Mono";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import type { MCPInfo } from "@/lib/api";

import { PRESET_TEXT, permissionText, presetChoices } from "./access";

interface Props {
    info: MCPInfo;
    scopes: readonly string[];
    onChange: (scopes: readonly string[]) => void;
}

// AccessStep chooses what an agent may do: a preset, or permission by
// permission.
export default function AccessStep({ info, scopes, onChange }: Props) {
    const [custom, setCustom] = useState(false);
    const same = (other: readonly string[]) => other.length === scopes.length && other.every((s) => scopes.includes(s));
    return (
        <div className="grid gap-2">
            {presetChoices(info).map((p) => (
                <ChoiceCard
                    key={p.id}
                    title={PRESET_TEXT[p.id].title}
                    badge={p.id === "run" && <Badge tone="warning">Changes hosts</Badge>}
                    selected={!custom && !p.blocked && same(p.scopes)}
                    disabled={!!p.blocked}
                    onClick={() => {
                        setCustom(false);
                        onChange(p.scopes);
                    }}
                >
                    <span>{PRESET_TEXT[p.id].description}</span>
                    {p.blocked && <span>{p.blocked}</span>}
                    {!p.blocked && p.missing.length > 0 && (
                        <span>Without what your role does not include: {p.missing.join(", ")}.</span>
                    )}
                </ChoiceCard>
            ))}
            <ChoiceCard title="Choose each permission" selected={custom} onClick={() => setCustom(true)}>
                For example only files, or no command history.
            </ChoiceCard>
            {custom && (
                <fieldset className="grid gap-1 px-3 py-2">
                    <legend className="sr-only">Permissions</legend>
                    {info.permissions.map((p) => (
                        <CheckboxLabel
                            key={p.slug}
                            checked={scopes.includes(p.slug)}
                            disabled={!p.held || !p.on}
                            onChange={(on) => onChange(on ? [...scopes, p.slug] : scopes.filter((s) => s !== p.slug))}
                        >
                            <span className="py-1">
                                {permissionText(p.slug)}
                                <span className="block text-xs text-text-muted">
                                    <Mono>{p.slug}</Mono>
                                    {!p.held && " · not in your role"}
                                    {p.held && !p.on && ` · off on this server (${p.setting})`}
                                </span>
                            </span>
                        </CheckboxLabel>
                    ))}
                </fieldset>
            )}
            {scopes.includes("hosts:exec") && (
                <Alert tone="warning" title="This agent will be able to run commands">
                    Text in a file or a log can be written to mislead an AI agent. Leave the confirmation in your client
                    on, and read each command before you allow it.
                </Alert>
            )}
        </div>
    );
}
