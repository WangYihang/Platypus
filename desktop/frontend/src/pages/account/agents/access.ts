import type { AccountPAT, MCPInfo, MCPPresetID } from "@/lib/api";
import { t } from "@/i18n";

// What an AI agent may do, in words. Which permissions there are, and
// which preset has which, comes from the server's table of tools.

export const AGENTS_PATH = "/account/ai-agents";


export interface PresetChoice {
    id: MCPPresetID;
    // What a token would get: the preset's scopes the role includes.
    scopes: string[];
    // The preset's scopes the role does not include.
    missing: string[];
    // Why it cannot be chosen.
    blocked?: string;
}

// presetChoices are the presets as this user and this server allow them. A
// preset that comes down to a weaker one cannot be chosen.
export function presetChoices(info: MCPInfo): PresetChoice[] {
    const known = new Map(info.permissions.map((p) => [p.slug, p]));
    let before = 0;
    return info.presets.map(({ id, scopes }) => {
        const off = scopes.map((s) => known.get(s)).find((p) => p && !p.on);
        const held = scopes.filter((s) => known.get(s)?.held);
        const adds = held.length > before;
        before = held.length;
        return {
            id,
            scopes: held,
            missing: scopes.filter((s) => !known.get(s)?.held),
            blocked: off
                ? t("account:agents.blocked.off", { setting: off.setting ?? "" })
                : adds
                  ? undefined
                  : t("account:agents.blocked.role"),
        };
    });
}

// accessOf names a token's access: the preset with the same scopes, or
// that it was put together by hand.
export function accessOf(token: AccountPAT, info: MCPInfo | undefined): string {
    const scopes = new Set(token.scopes);
    const same = info && presetChoices(info).find((p) => p.scopes.length === scopes.size && p.scopes.every((s) => scopes.has(s)));
    return t(`account:agents.preset.${same?.id ?? "custom"}`);
}
