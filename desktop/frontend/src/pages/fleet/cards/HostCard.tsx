import { Cpu } from "lucide-react";

import Mono from "@/components/Mono";
import RelativeTime from "@/components/RelativeTime";
import RemoteAddr from "@/components/RemoteAddr";
import StatusDot from "@/components/StatusDot";
import StatusPill from "@/components/StatusPill";
import { palette, radius, space } from "@/layout/theme";
import type { AgentUpgradeHost, Host } from "@/lib/api";
import AgentUpgradeBadge from "@/pages/fleet/AgentUpgradeBadge";
import { hostOnline } from "@/lib/time";

import HostTagChips from "@/pages/fleet/tags/HostTagChips";

import ApprovalActions from "./ApprovalActions";
import { PendingConflict } from "./HostConflict";
import Dim from "./Dim";
import SecurityBadge from "./SecurityBadge";
import { MachineTypeIcon } from "./machineIcons";
import { formatMem, osLabel } from "./format";

interface Props {
    host: Host;
    onOpen: () => void;
    approving: boolean;
    rejecting: boolean;
    onApprove: () => void;
    onReject: () => void;
    /** Set when the host needs an agent upgrade (#408). */
    upgrade?: AgentUpgradeHost;
    latestAgentVersion?: string;
    /** Tag filters in force; clicking a tag chip toggles one (#503). */
    activeTags?: readonly string[];
    onToggleTag?: (tag: string) => void;
}

// HostCard is one tile in the Fleet card grid. Three visual modes,
// driven entirely by `host.approval_status`:
//
//   approved → standard card
//   pending  → standard card + warning pill + inline Approve/Reject
//              (replaces the round-trip through /fleet/approvals for
//              the common single-host case)
//   rejected → standard card with a muted "rejected" pill
//
// Clicking anywhere on the card opens the host detail. The card itself
// is a plain container, not a button, because it holds other controls
// (tag chips, Approve / Reject) and a button may not contain buttons
// (#520). The hostname is the one real button: it carries keyboard
// focus and the accessible name, its pointer-transparent ::after draws
// the focus ring round the whole card, and its click (mouse or Enter /
// Space) bubbles to the card's onClick. The nested controls stop
// propagation so using them does not also open the host.
export default function HostCard({
    host,
    onOpen,
    approving,
    rejecting,
    onApprove,
    onReject,
    upgrade,
    latestAgentVersion,
    activeTags = [],
    onToggleTag = () => {},
}: Props) {
    const online = hostOnline(host);
    const primary =
        host.primary_alias ||
        host.hostname ||
        host.machine_id?.slice(0, 8) ||
        "unknown";
    const pending = host.approval_status === "pending";
    const rejected = host.approval_status === "rejected";

    return (
        <div
            onClick={onOpen}
            data-testid="fleet-card"
            data-online={online ? "true" : "false"}
            data-approval={host.approval_status}
            style={{
                position: "relative",
                background: palette.surface,
                border: `1px solid ${pending ? palette.warning : palette.border}`,
                borderRadius: radius.md,
                padding: `${space[4]}px ${space[4]}px ${space[3]}px`,
                cursor: "pointer",
                display: "flex",
                flexDirection: "column",
                gap: space[3],
                transition: "border-color 120ms ease, background 120ms ease",
                color: palette.textPrimary,
                fontFamily: "var(--font-geist-mono)",
            }}
        >
            <div
                style={{
                    display: "flex",
                    alignItems: "center",
                    gap: space[2],
                    minWidth: 0,
                }}
            >
                <span style={{ flexShrink: 0 }}>
                    <MachineTypeIcon type={host.machine_type} />
                </span>
                <StatusDot status={online ? "online" : "offline"} />
                <button
                    type="button"
                    data-testid="fleet-card-open"
                    className="cursor-pointer text-left outline-none after:pointer-events-none after:absolute after:inset-0 after:rounded-md focus-visible:after:ring-2 focus-visible:after:ring-ring"
                    style={{
                        fontWeight: 600,
                        fontSize: 14,
                        whiteSpace: "nowrap",
                        overflow: "hidden",
                        textOverflow: "ellipsis",
                        flex: 1,
                        minWidth: 0,
                    }}
                    title={primary}
                >
                    {primary}
                </button>
                {pending && <StatusPill tone="warning">pending</StatusPill>}
                {rejected && <StatusPill tone="neutral">rejected</StatusPill>}
                <AgentUpgradeBadge row={upgrade} latest={latestAgentVersion} />
                <SecurityBadge
                    counts={host.security_severity_counts ?? null}
                    scannedAtUnix={host.security_scanned_at_unix}
                    compact
                />
            </div>

            <HostTagChips tags={host.tags} active={activeTags} onToggle={onToggleTag} />

            <HostCardDetails host={host} />

            <HostCardFooter host={host} online={online} />

            <PendingConflict host={host} style={{ marginTop: space[2] }} />

            {pending && (
                <ApprovalActions
                    host={host}
                    approving={approving}
                    rejecting={rejecting}
                    onApprove={onApprove}
                    onReject={onReject}
                />
            )}
        </div>
    );
}

// HostCardDetails is the card's OS / arch / IP / egress / hardware grid.
function HostCardDetails({ host }: { host: Host }) {
    return (
        <div
            style={{
                display: "grid",
                gridTemplateColumns: "auto 1fr",
                rowGap: 4,
                columnGap: space[2],
                fontSize: 12,
                color: palette.textSecondary,
            }}
        >
            <span style={{ color: palette.textMuted }}>OS</span>
            <span
                style={{
                    whiteSpace: "nowrap",
                    overflow: "hidden",
                    textOverflow: "ellipsis",
                }}
            >
                {osLabel(host) ?? <Dim>—</Dim>}
            </span>
            <span style={{ color: palette.textMuted }}>Arch</span>
            <span>
                {host.arch ? <Mono>{host.arch}</Mono> : <Dim>—</Dim>}
            </span>
            <span style={{ color: palette.textMuted }}>IP</span>
            <span>
                {host.primary_ip ? (
                    <RemoteAddr addr={host.primary_ip} info={host.primary_ip_info} />
                ) : (
                    <Dim>—</Dim>
                )}
            </span>
            <span style={{ color: palette.textMuted }}>Egress</span>
            <span>
                {host.egress_ip ? (
                    <RemoteAddr addr={host.egress_ip} info={host.egress_ip_info} />
                ) : (
                    <Dim>—</Dim>
                )}
            </span>
            <span style={{ color: palette.textMuted }}>Hardware</span>
            <span
                style={{
                    display: "inline-flex",
                    alignItems: "center",
                    gap: space[2],
                }}
            >
                <span
                    style={{
                        display: "inline-flex",
                        alignItems: "center",
                        gap: 4,
                    }}
                >
                    <Cpu className="size-3" />
                    {host.num_cpu ? `${host.num_cpu}×` : "—"}
                </span>
                <span style={{ color: palette.border }}>·</span>
                <span>{formatMem(host.mem_total_bytes)}</span>
            </span>
        </div>
    );
}

// HostCardFooter shows the machine id (or "fp pending") and last seen.
function HostCardFooter({ host, online }: { host: Host; online: boolean }) {
    return (
        <div
            style={{
                display: "flex",
                justifyContent: "space-between",
                alignItems: "center",
                fontSize: 11,
                color: palette.textMuted,
                borderTop: `1px solid ${palette.border}`,
                paddingTop: space[2],
            }}
        >
            <span>
                {host.machine_id ? (
                    <Mono size={11}>{host.machine_id.slice(0, 12)}…</Mono>
                ) : (
                    "fp pending"
                )}
            </span>
            <RelativeTime value={host.last_seen_at} online={online} />
        </div>
    );
}
