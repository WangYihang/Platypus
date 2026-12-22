// Shared <Badge> primitive — collapses six near-identical *Badge
// components (StateBadge in two Services tabs, StateBadge in Tasks,
// PriorityBadge in Logs, RiskBadge in FileCaps, ActionBadge in
// Firewall) into a single visual atom.
//
// Per-tab business logic stays where it belongs (each plugin keeps
// its own Record<string, BadgeTone> mapping field-value → semantic
// tone); only the rendering is centralised.

import type { ReactNode } from "react";

import { font, radius, tones } from "../../../../layout/theme";

export type BadgeTone = "success" | "info" | "warning" | "danger" | "muted";

export interface BadgeProps {
    tone: BadgeTone;
    /**
     * Outline shape:
     *   - "pill" (fully round) — the Services-style state pill.
     *   - "tag"  (radius.sm)  — the Firewall/Tasks/Priority style.
     * Defaults to "pill" since five of the six existing call sites
     * use it.
     */
    shape?: "pill" | "tag";
    children: ReactNode;
}

export function Badge({ tone, shape = "pill", children }: BadgeProps) {
    const { fg, bg } = tones[tone === "muted" ? "neutral" : tone];
    return (
        <span
            data-tone={tone}
            data-shape={shape}
            style={{
                display: "inline-block",
                padding: "2px 8px",
                borderRadius: shape === "pill" ? radius.pill : radius.sm,
                fontSize: font.size.xs,
                fontWeight: 600,
                color: fg,
                background: bg,
            }}
        >
            {children}
        </span>
    );
}
