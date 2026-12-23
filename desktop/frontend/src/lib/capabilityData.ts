// Capability family metadata. Mirrors the agent-side
// CapabilityID enum in internal/pluginbundle/manifest.go but adds
// a coarse risk tier the UI uses to colour badges and order the
// checklist. Its texts are in lib/capabilities.
//
// The website reads this file without the web UI around it
// (website/src/lib/permissions.mjs), so it imports nothing.
//
// Risk tiers — judged against "what an unrestricted misuse of this
// capability could let a hostile plugin do":
//   high   — exec arbitrary commands, write to disk, talk to network
//   medium — read potentially sensitive files (paths still scoped
//            by the manifest's `paths`)
//   low    — no host-side state mutation; per-plugin or read-only
//            of the agent's own metadata
//
// The agent's host fns enforce both the granted-set check and the
// path/command/host scope; this metadata is purely UX colouring.

export type CapabilityRisk = "low" | "medium" | "high";

export type CapabilityFamily =
    | "log"
    | "kv"
    | "sysinfo"
    | "fs.read"
    | "fs.write"
    | "exec"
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

// --- Capability collections -----------------------------------------
//
// Operators almost never want to grant individual primitives — they
// want a coherent group ("can read files", "can run commands +
// processes"). Collections are presets that map a single click to
// the underlying capability families.
//
// Design intent:
//   · Five tiers ordered by power: read-only → file mgmt → process →
//     network → full. Operators pick the lowest tier that still lets
//     the plugin do its job.
//   · Each collection is OPEN — operators can still tick individual
//     families afterwards; selecting a collection just pre-fills
//     them. Likewise, deselecting a collection unticks its members.
//   · "Logging" is granted by every collection (and implicitly by
//     the agent for every plugin). It's not surfaced as a separate
//     toggle since that would be noise.
//   · The "Custom" path — picking individual families with no
//     collection selected — is always available; collections are a
//     convenience layer, not a constraint.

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
        families: ["log", "sysinfo", "fs.read", "exec", "process", "kv"],
    },
    {
        id: "network",
        risk: "high",
        families: ["log", "sysinfo", "fs.read", "net.http", "net.dial", "net.listen", "kv"],
    },
    {
        id: "full",
        risk: "high",
        families: ["log", "sysinfo", "fs.read", "fs.write", "exec", "process", "net.http", "net.dial", "net.listen", "kv"],
    },
];
