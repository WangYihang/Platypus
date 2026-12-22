import type { ReactNode } from "react";

import { font, radius, tones, type Tone } from "../layout/theme";

interface Props {
    tone?: Tone;
    children: ReactNode;
}

// StatusPill is a rounded-full status badge: 1px coloured border, same
// coloured text, transparent fill. Replaces ad-hoc <Tag> usage for
// status presentation. Sized to sit comfortably on dense table rows.
export default function StatusPill({ tone = "neutral", children }: Props) {
    const c = tones[tone].fg;
    return (
        <span
            style={{
                display: "inline-flex",
                alignItems: "center",
                gap: 4,
                padding: "1px 8px",
                fontSize: font.size.xs,
                fontWeight: 500,
                lineHeight: 1.6,
                color: c,
                border: `1px solid ${c}`,
                borderRadius: radius.pill,
                background: "transparent",
                whiteSpace: "nowrap",
            }}
        >
            {children}
        </span>
    );
}
