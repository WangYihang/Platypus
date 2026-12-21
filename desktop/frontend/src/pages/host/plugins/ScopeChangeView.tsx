import type { CapabilityScope, ScopeChange } from "@/lib/api/agents/plugins";

// ScopeChangeView shows how an upgrade changes what a plugin may do on
// a host (#475): what widens (and so needs approval) first, then what
// narrows. Shared by the host upgrade dialog and the fleet updates
// panel.

interface Line {
    key: string;
    text: string;
    widens: boolean;
}

function entries(scope: CapabilityScope): string[] {
    return [...(scope.paths ?? []), ...(scope.commands ?? []), ...(scope.hosts ?? [])];
}

/** The change as lines of plain text, widening lines first. */
export function scopeChangeLines(ch: ScopeChange): Line[] {
    return [...wideningLines(ch), ...narrowingLines(ch)];
}

function wideningLines(ch: ScopeChange): Line[] {
    const out: Line[] = [];
    if (!ch.known) {
        out.push({
            key: "unknown",
            text: "Unknown previous scope: the agent does not report what the installed version may do, so the whole new scope needs approval.",
            widens: true,
        });
        for (const s of ch.scopes ?? []) {
            const e = entries(s);
            out.push({ key: `scope-${s.family}`, text: `${s.family}${e.length ? `: ${e.join(", ")}` : ""}`, widens: true });
        }
    }
    if (ch.publisher_changed) {
        out.push({ key: "publisher", text: `Publisher key changes: ${ch.from_key_id || "none"} → ${ch.to_key_id}`, widens: true });
    }
    for (const f of ch.added_families ?? []) {
        out.push({ key: `added-${f}`, text: `Newly granted: ${f}`, widens: true });
    }
    for (const [f, e] of Object.entries(ch.widened ?? {})) {
        out.push({ key: `widened-${f}`, text: `${f} reaches more: ${e.join(", ")}`, widens: true });
    }
    return out;
}

function narrowingLines(ch: ScopeChange): Line[] {
    const out: Line[] = [];
    for (const [f, e] of Object.entries(ch.narrowed ?? {})) {
        out.push({ key: `narrowed-${f}`, text: `${f} reaches less: ${e.join(", ")}`, widens: false });
    }
    for (const f of ch.revoked ?? []) {
        out.push({ key: `revoked-${f}`, text: `No longer granted (the new version does not request it): ${f}`, widens: false });
    }
    const ungranted = (ch.newly_declared ?? []).filter((f) => !ch.granted_capabilities.includes(f));
    if (ungranted.length) {
        out.push({ key: "ungranted", text: `Requested but left ungranted: ${ungranted.join(", ")}`, widens: false });
    }
    return out;
}

export default function ScopeChangeView({ change }: { change: ScopeChange }) {
    const lines = scopeChangeLines(change);
    return (
        <div data-testid="scope-change" className="flex flex-col gap-1.5 text-sm">
            <div className="text-text-secondary">
                {change.from_version} → {change.to_version} · granted after the change:{" "}
                <span className="font-mono text-xs">{change.granted_capabilities.join(", ") || "none"}</span>
            </div>
            {lines.length === 0 ? (
                <div className="text-text-secondary">What the plugin may do does not change.</div>
            ) : (
                <ul className="flex flex-col gap-1 rounded-md border border-border p-2">
                    {lines.map((l) => (
                        <li
                            key={l.key}
                            data-widens={l.widens}
                            className={l.widens ? "text-warning" : "text-text-secondary"}
                        >
                            {l.widens ? "+ " : "− "}
                            {l.text}
                        </li>
                    ))}
                </ul>
            )}
        </div>
    );
}
