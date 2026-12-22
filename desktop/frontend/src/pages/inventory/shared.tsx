// Pieces shared by the fleet inventory search panels (#464).
import { ReactNode, useState } from "react";
import { Link } from "react-router-dom";
import { toast } from "sonner";

import EmptyState from "../../components/EmptyState";
import Mono from "../../components/Mono";
import { font, palette, radius, space } from "../../layout/theme";
import { ExportFormat, Host, exportInventoryBlob } from "../../lib/api";
import { deniedPermission } from "../../lib/deniedPermission";
import { humanizeError } from "../../lib/humanizeError";

import { Button } from "@/components/ui/button";
import {
    Select,
    SelectContent,
    SelectItem,
    SelectTrigger,
    SelectValue,
} from "@/components/ui/select";

const ALL = "_all";

export function HostSelect({
    hosts,
    value,
    onChange,
}: {
    hosts: Host[];
    value: string;
    onChange: (v: string) => void;
}) {
    return (
        <Select value={value || ALL} onValueChange={(v) => onChange(v === ALL ? "" : v)}>
            <SelectTrigger style={{ minWidth: 180 }} size="sm" aria-label="Host">
                <SelectValue placeholder="All hosts" />
            </SelectTrigger>
            <SelectContent>
                <SelectItem value={ALL}>All hosts</SelectItem>
                {hosts.map((h) => (
                    <SelectItem key={h.id} value={h.id}>
                        {h.primary_alias || h.hostname || h.id}
                    </SelectItem>
                ))}
            </SelectContent>
        </Select>
    );
}

export function FilterRow({ children, onSubmit }: { children: ReactNode; onSubmit: () => void }) {
    return (
        <form
            onSubmit={(e) => {
                e.preventDefault();
                onSubmit();
            }}
            style={{ display: "flex", gap: space[2], flexWrap: "wrap", alignItems: "center", fontSize: font.size.xs }}
        >
            {children}
            <Button type="submit" size="sm">
                Search
            </Button>
        </form>
    );
}

function saveBlob(blob: Blob, filename: string) {
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = filename;
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1_000);
}

/** CSV / JSON export of the applied filters; disabled until a search ran. */
export function ExportButtons({
    projectID,
    projectSlug,
    kind,
    params,
}: {
    projectID: string;
    projectSlug: string;
    kind: "env" | "command-history";
    params: URLSearchParams | null;
}) {
    const [busy, setBusy] = useState(false);
    const run = async (format: ExportFormat) => {
        if (!params) return;
        setBusy(true);
        try {
            const blob = await exportInventoryBlob(projectID, kind, params, format);
            saveBlob(blob, `inventory-${kind}-${projectSlug}.${format}`);
            toast.success(`Exported as ${format.toUpperCase()}`);
        } catch (e) {
            toast.error(`export: ${humanizeError(e)}`);
        } finally {
            setBusy(false);
        }
    };
    return (
        <div style={{ display: "flex", gap: space[1] }}>
            {(["csv", "json"] as const).map((f) => (
                <Button key={f} size="sm" variant="outline" disabled={!params || busy} onClick={() => void run(f)}>
                    Export {f.toUpperCase()}
                </Button>
            ))}
        </div>
    );
}

export function SearchError({ error, what }: { error: unknown; what: string }) {
    const perm = deniedPermission(error);
    if (perm) {
        return (
            <EmptyState
                title={`You cannot search ${what}`}
                description={
                    <span>
                        Your project role lacks the <Mono>{perm}</Mono> permission.
                    </span>
                }
            />
        );
    }
    return (
        <div
            role="alert"
            style={{
                padding: `${space[2]} ${space[3]}`,
                border: `1px solid ${palette.danger}`,
                borderRadius: radius.md,
                color: palette.danger,
                fontSize: font.size.xs,
            }}
        >
            {humanizeError(error)}
        </div>
    );
}

export interface HostGroup<T> {
    hostID: string;
    hostname: string;
    rows: T[];
}

/** Groups rows by host, keeping the order hosts first appear in. */
export function groupByHost<T extends { host_id: string; hostname: string }>(rows: T[]): HostGroup<T>[] {
    const groups = new Map<string, HostGroup<T>>();
    for (const r of rows) {
        let g = groups.get(r.host_id);
        if (!g) {
            g = { hostID: r.host_id, hostname: r.hostname, rows: [] };
            groups.set(r.host_id, g);
        }
        g.rows.push(r);
    }
    return [...groups.values()];
}

export function HostGroupHeader({
    projectSlug,
    group,
    tab,
}: {
    projectSlug: string;
    group: HostGroup<unknown>;
    tab: string;
}) {
    return (
        <div style={{ display: "flex", gap: space[2], alignItems: "baseline", padding: `${space[2]} 0` }}>
            <Link to={`/projects/${projectSlug}/hosts/${group.hostID}/${tab}`} style={{ fontWeight: 600 }}>
                {group.hostname || group.hostID}
            </Link>
            <span style={{ color: palette.textMuted, fontSize: font.size.xs }}>
                {group.rows.length} match{group.rows.length === 1 ? "" : "es"}
            </span>
        </div>
    );
}

export function Note({ children }: { children: ReactNode }) {
    return (
        <div role="note" style={{ color: palette.textSecondary, fontSize: font.size.xs }}>
            {children}
        </div>
    );
}
