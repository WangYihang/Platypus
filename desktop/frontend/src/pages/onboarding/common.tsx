
import { font, palette, radius, space } from "../../layout/theme";
import { normaliseURL } from "../../lib/servers";
import { Alert } from "@/components/ui/alert";
import { useT } from "@/i18n";

// Shared bits used by multiple onboarding steps.

export function ConfirmedBanner({ url, hint }: { url: string; hint: string }) {
    return (
        <Alert tone="success" title={<span className="font-mono text-xs">{normaliseURL(url)}</span>}>
            {hint}
        </Alert>
    );
}

export function StepHeading({ title, subtitle }: { title: string; subtitle: string }) {
    return (
        <div>
            <h2 className="text-lg font-semibold">{title}</h2>
            <p className="mt-1 text-sm text-text-secondary">{subtitle}</p>
        </div>
    );
}

export function ProgressPill({ step, total }: { step: number; total: number }) {
    const t = useT();
    return (
        <div
            style={{
                display: "flex",
                alignItems: "center",
                gap: space[2],
                justifyContent: "center",
                marginBottom: space[4],
                color: palette.textMuted,
                fontSize: font.size.xs,
                fontFamily: font.mono,
            }}
        >
            <span>
                {t("onboarding:step", { step, total })}
            </span>
            <div style={{ display: "flex", gap: 4 }}>
                {Array.from({ length: total }).map((_, i) => (
                    <span
                        key={i}
                        style={{
                            width: 24,
                            height: 3,
                            borderRadius: radius.pill,
                            background: i < step ? palette.textPrimary : palette.border,
                        }}
                    />
                ))}
            </div>
        </div>
    );
}
