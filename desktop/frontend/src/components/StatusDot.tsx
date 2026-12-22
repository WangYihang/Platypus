import { palette } from "../layout/theme";

type Status = "online" | "offline" | "warning" | "error";

interface Props {
    status: Status;
    size?: number;
    title?: string;
}

const colors: Record<Status, string> = {
    online: palette.success,
    offline: palette.textMuted,
    warning: palette.warning,
    error: palette.danger,
};

// StatusDot is a tiny round indicator for online/offline-style states.
// Online has a halo and offline is a ring, so they differ by more than
// colour.
export default function StatusDot({ status, size = 8, title }: Props) {
    const color = colors[status];
    const isOnline = status === "online";
    return (
        <span
            title={title}
            aria-label={title || status}
            style={{
                display: "inline-block",
                width: size,
                height: size,
                borderRadius: "50%",
                background: status === "offline" ? undefined : color,
                border: status === "offline" ? `2px solid ${color}` : undefined,
                flexShrink: 0,
                boxShadow: isOnline ? `0 0 0 3px ${palette.successSoft}` : undefined,
            }}
        />
    );
}
