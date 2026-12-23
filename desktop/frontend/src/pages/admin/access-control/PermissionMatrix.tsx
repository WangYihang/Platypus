import { useMemo } from "react";

import CheckboxLabel from "@/components/CheckboxLabel";
import Mono from "@/components/Mono";
import type { RBACPermission } from "@/lib/api";
import { translated, useT } from "@/i18n";

type Permission = Pick<RBACPermission, "slug" | "resource"> & Partial<RBACPermission> & {
    // Why it cannot be chosen.
    blocked?: string;
};

interface Props {
    label?: string;
    permissions: Permission[];
    selected: Set<string>;
    onChange: (selected: Set<string>) => void;
}

// PermissionMatrix picks permissions, grouped by the resource they are on:
// what a role holds, and the scopes of an access token.
export default function PermissionMatrix({ label, permissions, selected, onChange }: Props) {
    const t = useT();
    const grouped = useMemo(() => {
        const m = new Map<string, Permission[]>();
        for (const p of permissions) m.set(p.resource, [...(m.get(p.resource) ?? []), p]);
        return Array.from(m.entries()).sort((a, b) => a[0].localeCompare(b[0]));
    }, [permissions]);

    function toggle(slug: string, on: boolean) {
        const next = new Set(selected);
        if (on) next.add(slug);
        else next.delete(slug);
        onChange(next);
    }

    return (
        <fieldset className="grid gap-3">
            <legend className="mb-2 text-sm font-medium">{label ?? t("common:labels.permissions")}</legend>
            {grouped.map(([resource, perms]) => (
                <div key={resource}>
                    <div className="mb-1 font-mono text-xs text-text-muted">{resource}</div>
                    <div className="grid gap-x-2 sm:grid-cols-2">
                        {perms.map((p) => (
                            <CheckboxLabel
                                key={p.slug}
                                checked={selected.has(p.slug)}
                                disabled={!!p.blocked}
                                onChange={(on) => toggle(p.slug, on)}
                            >
                                <span className="py-1">
                                    <Mono>{p.slug}</Mono>
                                    {p.description && (
                                        <span className="block text-xs text-text-muted">
                                            {translated("common:permissions", p.slug, p.description)}
                                        </span>
                                    )}
                                    {p.blocked && <span className="block text-xs text-text-secondary">{p.blocked}</span>}
                                </span>
                            </CheckboxLabel>
                        ))}
                    </div>
                </div>
            ))}
        </fieldset>
    );
}
