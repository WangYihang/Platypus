import {
    Boxes,
    HelpCircle,
    Laptop,
    Layers,
    type LucideIcon,
    Monitor,
    Server,
} from "lucide-react";

import Mono from "../../components/Mono";
import { palette, space } from "../../layout/theme";
import { Badge } from "@/components/ui/badge";

// Small presentational helpers shared across the Host Info / Sessions
// surfaces. Co-located so adding a new pill / status mapping doesn't
// have to re-thread imports across each card file.

// ApprovalStatusPill renders the host's approval_status on the host
// detail KPI strip. Each status maps to a tone in the existing
// vocabulary so it visually clusters with other badges (online /
// offline / fingerprint fallback) on the same row.
export function ApprovalStatusPill({
    status,
}: {
    status: "pending" | "approved" | "rejected";
}) {
    if (status === "approved") {
        return <Badge tone="success">approved</Badge>;
    }
    if (status === "rejected") {
        return <Badge tone="danger">rejected</Badge>;
    }
    return <Badge tone="warning">Pending approval</Badge>;
}

// BuildVersionValue renders the host's running agent build_version
// alongside an outdated/up-to-date indicator. Three visual states:
//
//   1. "—"        host hasn't reported a build_version yet (pre-
//                  versioning agent or not enrolled)
//   2. "1.6.0" + green "up to date" — host matches manifest head
//   3. "1.5.1" + amber "outdated · latest 1.6.0" — host trails
//
// `latest` is the current channel head from /v1/install/platforms;
// when it's empty (no manifest published, distributor disabled) we
// can't compare and just render the version with no pill.
export function BuildVersionValue({
    version,
    latest,
}: {
    version: string | undefined;
    latest: string | undefined;
}) {
    if (!version) return <Dim>—</Dim>;
    const cmp = !latest ? "unknown" : version === latest ? "match" : "mismatch";
    return (
        <span style={{ display: "inline-flex", alignItems: "center", gap: space[2] }}>
            <Mono size="sm">{version}</Mono>
            {cmp === "match" && <Badge tone="success">up to date</Badge>}
            {cmp === "mismatch" && (
                <Badge tone="warning">{`outdated · latest ${latest}`}</Badge>
            )}
        </span>
    );
}

// What a host is, by its machine_type.
export const MACHINE_TYPES: Record<string, { label: string; Icon: LucideIcon }> = {
    container: { label: "Container", Icon: Boxes },
    vm: { label: "Virtual machine", Icon: Layers },
    bare_metal: { label: "Bare metal", Icon: Server },
    laptop: { label: "Laptop", Icon: Laptop },
    desktop: { label: "Desktop", Icon: Monitor },
    unknown: { label: "Unknown", Icon: HelpCircle },
};

function Dim({ children }: { children: React.ReactNode }) {
    return <span style={{ color: palette.textSecondary }}>{children}</span>;
}
