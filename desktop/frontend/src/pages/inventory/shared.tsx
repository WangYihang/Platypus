// Pieces shared by the fleet inventory search panels (#464).
import { ReactNode, useState } from "react";
import { Link } from "react-router-dom";
import { toast } from "sonner";

import { font, palette, space } from "../../layout/theme";
import { ExportFormat, Host, exportInventoryBlob } from "../../lib/api";
import { humanizeError } from "../../lib/humanizeError";

import { Button } from "@/components/ui/button";
import OptionSelect from "@/components/OptionSelect";
import { hostHref } from "@/layout/nav";
import { hostName } from "@/lib/hostName";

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
        <OptionSelect
            aria-label="Host"
            size="sm"
            className="min-w-44"
            value={value}
            onChange={onChange}
            options={[
                { value: "", label: "All hosts" },
                ...hosts.map((h) => ({ value: h.id, label: hostName(h) })),
            ]}
        />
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
            <Link to={hostHref(projectSlug, group.hostID, tab)} style={{ fontWeight: 600 }}>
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
