import { cn } from "@/lib/cn";
import type { CapabilityScope, ScopeChange } from "@/lib/api/agents/plugins";
import { pluginCommand } from "@/lib/pluginCommand";
import { t, useT } from "@/i18n";
import Trans from "@/i18n/Trans";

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

/** Command lines have commas of their own, so each gets a line. */
const listed = (family: string, e: string[]) => (family === "commands" ? e.map((c) => `\n${pluginCommand(c)}`).join("") : e.join(", "));

/** The change as lines of plain text, widening lines first. */
export function scopeChangeLines(ch: ScopeChange): Line[] {
    return [...wideningLines(ch), ...narrowingLines(ch)];
}

function wideningLines(ch: ScopeChange): Line[] {
    const out: Line[] = [];
    if (!ch.known) {
        out.push({
            key: "unknown",
            text: t("plugins:scope.unknown"),
            widens: true,
        });
        for (const s of ch.scopes ?? []) {
            const e = entries(s);
            out.push({ key: `scope-${s.family}`, text: `${s.family}${e.length ? `: ${listed(s.family, e)}` : ""}`, widens: true });
        }
    }
    if (ch.publisher_changed) {
        out.push({ key: "publisher", text: t("plugins:scope.publisher", { from: ch.from_key_id || t("plugins:none"), to: ch.to_key_id }), widens: true });
    }
    for (const f of ch.added_families ?? []) {
        const e = (ch.scopes ?? []).filter((s) => s.family === f).flatMap(entries);
        const text = t("plugins:scope.added", { family: f });
        // An unknown change lists every scope above.
        out.push({ key: `added-${f}`, text: ch.known && e.length ? `${text}: ${listed(f, e)}` : text, widens: true });
    }
    for (const [f, e] of Object.entries(ch.widened ?? {})) {
        out.push({ key: `widened-${f}`, text: t("plugins:scope.widened", { family: f, entries: listed(f, e) }), widens: true });
    }
    return out;
}

function narrowingLines(ch: ScopeChange): Line[] {
    const out: Line[] = [];
    for (const [f, e] of Object.entries(ch.narrowed ?? {})) {
        out.push({ key: `narrowed-${f}`, text: t("plugins:scope.narrowed", { family: f, entries: listed(f, e) }), widens: false });
    }
    for (const f of ch.revoked ?? []) {
        out.push({ key: `revoked-${f}`, text: t("plugins:scope.revoked", { family: f }), widens: false });
    }
    const ungranted = (ch.newly_declared ?? []).filter((f) => !ch.granted_capabilities.includes(f));
    if (ungranted.length) {
        out.push({ key: "ungranted", text: t("plugins:scope.ungranted", { families: ungranted.join(", ") }), widens: false });
    }
    return out;
}

export default function ScopeChangeView({ change }: { change: ScopeChange }) {
    const t = useT();
    const lines = scopeChangeLines(change);
    return (
        <div data-testid="scope-change" className="flex flex-col gap-1.5 text-sm">
            <div className="text-text-secondary">
                {change.from_version} → {change.to_version} ·{" "}
                <Trans
                    k="plugins:scope.after"
                    parts={{
                        list: (
                            <span className="font-mono text-xs">
                                {change.granted_capabilities.join(", ") || t("plugins:none")}
                            </span>
                        ),
                    }}
                />
            </div>
            {lines.length === 0 ? (
                <div className="text-text-secondary">{t("plugins:scope.same")}</div>
            ) : (
                <ul className="flex flex-col gap-1 rounded-md border border-border p-2">
                    {lines.map((l) => (
                        <li
                            key={l.key}
                            data-widens={l.widens}
                            className={cn("whitespace-pre-wrap wrap-anywhere", l.widens ? "text-warning" : "text-text-secondary")}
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
