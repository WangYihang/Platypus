// The capabilities of internal/pluginbundle/manifest.go with a risk for colours and order;
// the agent enforces them. The texts are in lib/capabilities.
//
// The website reads this file alone (website/src/lib/permissions), so it imports nothing.
//
//   high    runs commands, writes to disk, uses the network
//   medium  reads files, within the manifest's paths
//   low     changes nothing on the host

export type CapabilityRisk = "low" | "medium" | "high";

export type CapabilityFamily =
    | "log"
    | "kv"
    | "sysinfo"
    | "fs.read"
    | "fs.write"
    | "exec"
    | "commands"
    | "net.http"
    | "net.dial"
    | "net.listen"
    | "process";

const CAPABILITY_RISK: Record<CapabilityFamily, CapabilityRisk> = {
    log: "low",
    kv: "low",
    sysinfo: "low",
    "fs.read": "medium",
    "fs.write": "high",
    exec: "high",
    commands: "high",
    "net.http": "high",
    process: "high",
    "net.dial": "high",
    "net.listen": "high",
};

// Forward-compatible fallback: unknown family from a newer plugin
// server. Treat as high-risk so an operator review is required.
export const capabilityRisk = (family: string): CapabilityRisk =>
    Object.hasOwn(CAPABILITY_RISK, family) ? CAPABILITY_RISK[family as CapabilityFamily] : "high";

// Sort order: high-risk first so the operator's eyes land on the
// dangerous entries before they start clicking.
const RISK_ORDER: Record<CapabilityRisk, number> = { high: 0, medium: 1, low: 2 };

export function sortCapabilities<T extends { family: string }>(caps: T[]): T[] {
    return [...caps].sort((a, b) => {
        const ra = RISK_ORDER[capabilityRisk(a.family)];
        const rb = RISK_ORDER[capabilityRisk(b.family)];
        if (ra !== rb) return ra - rb;
        return a.family.localeCompare(b.family);
    });
}

// Collections tick several capabilities at once, from reading to everything. Single ones
// can be changed afterwards. "Logging" is in each and not shown.

export type CollectionID = "read-only" | "file-management" | "process" | "network" | "full";

export interface CollectionData {
    id: CollectionID;
    risk: CapabilityRisk;
    /** Capability families auto-granted when this collection is picked. */
    families: CapabilityFamily[];
}

export const COLLECTIONS: CollectionData[] = [
    {
        id: "read-only",
        risk: "low",
        families: ["log", "sysinfo", "fs.read", "kv"],
    },
    {
        id: "file-management",
        risk: "medium",
        families: ["log", "sysinfo", "fs.read", "fs.write", "kv"],
    },
    {
        id: "process",
        risk: "high",
        families: ["log", "sysinfo", "fs.read", "exec", "commands", "process", "kv"],
    },
    {
        id: "network",
        risk: "high",
        families: ["log", "sysinfo", "fs.read", "net.http", "net.dial", "net.listen", "kv"],
    },
    {
        id: "full",
        risk: "high",
        families: ["log", "sysinfo", "fs.read", "fs.write", "exec", "commands", "process", "net.http", "net.dial", "net.listen", "kv"],
    },
];
