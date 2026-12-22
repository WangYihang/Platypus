import { useState } from "react";

import { type Choice, ChoiceGroup } from "@/components/ChoiceCard";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import type { MCPInfo, MCPPermission } from "@/lib/api";
import PermissionMatrix from "@/pages/admin/access-control/PermissionMatrix";

import { PRESET_TEXT, presetChoices } from "./access";

const CUSTOM = "custom";

interface Props {
    info: MCPInfo;
    scopes: readonly string[];
    onChange: (scopes: readonly string[]) => void;
}

// AccessStep chooses what an agent may do: a preset, or permission by
// permission.
export default function AccessStep({ info, scopes, onChange }: Props) {
    const presets = presetChoices(info);
    const [chosen, setChosen] = useState<string>(presets[0].blocked ? "" : presets[0].id);
    const choices: Choice[] = [
        ...presets.map((p) => ({
            value: p.id,
            title: PRESET_TEXT[p.id].title,
            badge: p.id === "run" && <Badge tone="warning">Changes hosts</Badge>,
            disabled: !!p.blocked,
            children: (
                <>
                    <span>{PRESET_TEXT[p.id].description}</span>
                    {p.blocked && <span>{p.blocked}</span>}
                    {!p.blocked && p.missing.length > 0 && (
                        <span>Without what your role does not include: {p.missing.join(", ")}.</span>
                    )}
                </>
            ),
        })),
        { value: CUSTOM, title: "Choose each permission", children: "For example only files, or no command history." },
    ];
    return (
        <div className="grid gap-2">
            <ChoiceGroup
                label="What it may do"
                choices={choices}
                value={chosen}
                onChange={(id) => {
                    setChosen(id);
                    const preset = presets.find((p) => p.id === id);
                    if (preset) onChange(preset.scopes);
                }}
            />
            {chosen === CUSTOM && (
                <div className="px-3 py-2">
                    <PermissionMatrix
                        permissions={info.permissions.map((p) => ({ ...p, blocked: blockedReason(p) }))}
                        selected={new Set(scopes)}
                        onChange={(next) => onChange([...next])}
                    />
                </div>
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

function blockedReason(p: MCPPermission): string | undefined {
    if (!p.held) return "Not in your role";
    return p.on ? undefined : `Off on this server (${p.setting})`;
}
