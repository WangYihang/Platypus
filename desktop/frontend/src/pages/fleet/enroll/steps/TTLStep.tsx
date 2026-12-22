import { Input } from "@/components/ui/input";
import { font, palette } from "../../../../layout/theme";
import { formatSeconds } from "../../../../lib/time";

interface Props {
    ttlSeconds: number | undefined;
    onChange: (v: number | undefined) => void;
    maxUses: number | undefined;
    onMaxUsesChange: (v: number | undefined) => void;
}

export default function TTLStep({
    ttlSeconds,
    onChange,
    maxUses,
    onMaxUsesChange,
}: Props) {
    return (
        <div className="space-y-3" data-testid="enroll-wizard-ttl">
            <div style={{ fontSize: font.size.sm, color: palette.textSecondary }}>
                Set how long this install URL remains valid and how many times
                it can be fetched.
            </div>
            <label className="block space-y-1">
                <span style={{ fontSize: font.size.xs, color: palette.textMuted }}>
                    Expires in (seconds)
                </span>
                <Input
                    type="number"
                    inputMode="numeric"
                    placeholder="300 (= 5m)"
                    value={ttlSeconds ?? ""}
                    onChange={(e) =>
                        onChange(e.target.value === "" ? undefined : Number(e.target.value))
                    }
                />
                <div style={{ fontSize: font.size.xs, color: palette.textMuted }}>
                    {typeof ttlSeconds === "number" && ttlSeconds > 0
                        ? `Current: ${formatSeconds(ttlSeconds)}`
                        : "Default 300 seconds (5 minutes). Use 2592000 for 30d or 31536000 for 1y."}
                </div>
            </label>
            <label className="block space-y-1">
                <span style={{ fontSize: font.size.xs, color: palette.textMuted }}>
                    Max URL uses
                </span>
                <Input
                    type="number"
                    inputMode="numeric"
                    placeholder="1"
                    data-testid="enroll-wizard-install-max-uses"
                    value={maxUses ?? ""}
                    onChange={(e) =>
                        onMaxUsesChange(
                            e.target.value === "" ? undefined : Number(e.target.value),
                        )
                    }
                />
                <div style={{ fontSize: font.size.xs, color: palette.textMuted }}>
                    Each fetch mints a fresh single-use enrollment token. Default 1
                    (one-shot); set higher for a reusable install link.
                </div>
            </label>
        </div>
    );
}
