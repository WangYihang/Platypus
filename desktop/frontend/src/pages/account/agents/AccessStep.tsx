import { useState } from "react";

import { type Choice, ChoiceGroup } from "@/components/ChoiceCard";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import type { MCPInfo, MCPPermission } from "@/lib/api";
import PermissionMatrix from "@/pages/admin/access-control/PermissionMatrix";

import { presetChoices } from "./access";
import { t, useT } from "@/i18n";

const CUSTOM = "custom";

interface Props {
    info: MCPInfo;
    scopes: readonly string[];
    onChange: (scopes: readonly string[]) => void;
}

// AccessStep chooses what an agent may do: a preset, or permission by
// permission.
export default function AccessStep({ info, scopes, onChange }: Props) {
    const t = useT();
    const presets = presetChoices(info);
    const [first] = presets;
    const [chosen, setChosen] = useState<string>(first && !first.blocked ? first.id : "");
    const choices: Choice[] = [
        ...presets.map((p) => ({
            value: p.id,
            title: t(`account:agents.preset.${p.id}`),
            badge: p.id === "run" && <Badge tone="warning">{t("account:agents.permissions.changes")}</Badge>,
            disabled: !!p.blocked,
            children: (
                <>
                    <span>{t(`account:agents.presetNote.${p.id}`)}</span>
                    {p.blocked && <span>{p.blocked}</span>}
                    {!p.blocked && p.missing.length > 0 && (
                        <span>{t("account:agents.permissions.missing", { missing: p.missing.join(", ") })}</span>
                    )}
                </>
            ),
        })),
        { value: CUSTOM, title: t("account:agents.permissions.choose"), children: t("account:agents.permissions.chooseNote") },
    ];
    return (
        <div className="grid gap-2">
            <ChoiceGroup
                label={t("account:agents.connect.may")}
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
                <Alert tone="warning" title={t("account:agents.permissions.exec")}>
                    {t("account:agents.permissions.execNote")}
                </Alert>
            )}
        </div>
    );
}

function blockedReason(p: MCPPermission): string | undefined {
    if (!p.held) return t("account:agents.blocked.notInRole");
    return p.on ? undefined : t("account:agents.blocked.offShort", { setting: p.setting ?? "" });
}
