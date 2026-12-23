import { CSSProperties } from "react";

import { font, palette, radius } from "../layout/theme";
import { useT } from "@/i18n";
import { isHighUsage } from "@/lib/usage";

// UsageBar is the small bar of a percentage in lists. It is neutral until the value is high
// (isHighUsage), unless `color` is given.

interface Props {
    value: number;       // 0–100
    width?: number | string; // default 64 px
    color?: string;      // instead of the threshold colour
    showText?: boolean;  // default true; renders "{N}%" to the right
    label?: string;      // optional aria-label override (default "Usage")
    style?: CSSProperties;
    "data-testid"?: string;
}

export default function UsageBar({
    value,
    width = 64,
    color,
    showText = true,
    label,
    style,
    "data-testid": dataTestId,
}: Props) {
    const t = useT();
    const clamped = Math.max(0, Math.min(100, value));
    const fill = color ?? (isHighUsage(clamped) ? palette.warning : palette.textSecondary);
    return (
        <span
            data-testid={dataTestId}
            style={{
                display: "inline-flex",
                alignItems: "center",
                gap: 6,
                maxWidth: "100%",
                ...style,
            }}
        >
            <span
                role="progressbar"
                aria-valuenow={clamped}
                aria-valuemin={0}
                aria-valuemax={100}
                aria-label={label ?? t("common:usage")}
                style={{
                    display: "inline-block",
                    width,
                    height: 4,
                    background: palette.border,
                    borderRadius: radius.pill,
                    overflow: "hidden",
                    minWidth: 0,
                }}
            >
                <span
                    aria-hidden
                    style={{
                        display: "block",
                        width: `${clamped}%`,
                        height: "100%",
                        background: fill,
                        transition: "width 200ms ease-out, background 200ms ease-out",
                    }}
                />
            </span>
            {showText && (
                <span style={{ color: palette.textPrimary, fontSize: font.size.xs, fontVariantNumeric: "tabular-nums" }}>
                    {`${Math.round(clamped)}%`}
                </span>
            )}
        </span>
    );
}
