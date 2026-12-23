import { ArrowRight } from "lucide-react";
import { usePageTitle } from "@/lib/pageTitle";
import { useT } from "@/i18n";

import { font, palette, space } from "../../layout/theme";
import { Button } from "@/components/ui/button";

export default function WelcomeStep({ onNext }: { onNext: () => void }) {
    const t = useT();
    const heading = usePageTitle();
    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[4] }}>
            <div>
                <h1
                    ref={heading}
                    style={{
                        margin: 0,
                        fontSize: font.size.xl,
                        fontWeight: 600,
                        letterSpacing: -0.3,
                    }}
                >
                    {t("onboarding:welcome.title")}
                </h1>
                <p
                    style={{
                        margin: `${space[2]} 0 0`,
                        color: palette.textSecondary,
                        fontSize: font.size.base,
                        lineHeight: 1.6,
                    }}
                >
                    {t("onboarding:welcome.subtitle")}
                </p>
            </div>
            <Button onClick={onNext} size="lg" data-testid="onboarding-get-started">
                {t("onboarding:welcome.getStarted")}
                <ArrowRight className="size-4" />
            </Button>
        </div>
    );
}
