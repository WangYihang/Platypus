import { palette, tones, type Tone } from "@/layout/theme";

// StatusDot is the round status mark. Neutral (offline) is a ring and the
// rest are filled, so they differ by more than colour. Without a `title`
// it is decoration for the text beside it.
export default function StatusDot({
    tone,
    size = 8,
    title,
}: {
    tone: Tone;
    size?: number;
    title?: string;
}) {
    return (
        <span
            title={title}
            role={title ? "img" : undefined}
            aria-label={title}
            aria-hidden={title ? undefined : true}
            style={{
                display: "inline-block",
                boxSizing: "border-box",
                width: size,
                height: size,
                borderRadius: "50%",
                flexShrink: 0,
                ...(tone === "neutral"
                    ? { border: `2px solid ${palette.textMuted}` }
                    : { background: tone === "critical" ? palette.dangerSolid : tones[tone].fg }),
            }}
        />
    );
}
