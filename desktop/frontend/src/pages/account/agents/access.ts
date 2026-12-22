import type { AccountPAT, MCPInfo, MCPPresetID } from "@/lib/api";

// What an AI agent may do, in words. Which permissions there are, and
// which preset has which, comes from the server's table of tools.

export const AGENTS_PATH = "/account/ai-agents";

export const PRESET_TEXT: Record<MCPPresetID, { title: string; description: string }> = {
    look: {
        title: "Look at hosts",
        description: "Projects, hosts, running processes and alerts. No files, no commands, no changes. Process command lines can hold secrets.",
    },
    read: {
        title: "Read everything",
        description: "Also files, command history, logins and the inventory. These can hold passwords and keys. No changes.",
    },
    run: {
        title: "Read everything and run commands",
        description: "The agent can change or delete anything its commands reach on your hosts.",
    },
};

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
                ? `Off on this server. Whoever runs it can allow it with ${off.setting}.`
                : adds
                  ? undefined
                  : "Your role does not include this.",
        };
    });
}

// accessOf names a token's access: the preset with the same scopes, or
// that it was put together by hand.
export function accessOf(token: AccountPAT, info: MCPInfo | undefined): string {
    const scopes = new Set(token.scopes);
    const same = info && presetChoices(info).find((p) => p.scopes.length === scopes.size && p.scopes.every((s) => scopes.has(s)));
    return same ? PRESET_TEXT[same.id].title : "Custom";
}
