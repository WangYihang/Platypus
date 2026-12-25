
import { palette, space } from "../../../layout/theme";
import { Button } from "@/components/ui/button";

import { Step } from "./steps";
import { useT } from "@/i18n";

interface Props {
    step: Step;
    submitting: boolean;
    canNext: boolean;
    canGenerate: boolean;
    isFirst: boolean;
    onBack: () => void;
    onNext: () => void;
    onGenerate: () => void;
    onFinish: () => void;
    /** The host of the command is there. */
    arrived: boolean;
}

// WizardFooter renders the per-step action row at the bottom of the
// EnrollAgentWizard. The dialog's own X button already handles
// dismissal, so the footer carries only the navigation actions.
export default function WizardFooter({
    step,
    submitting,
    canNext,
    canGenerate,
    isFirst,
    onBack,
    onNext,
    onGenerate,
    onFinish,
    arrived,
}: Props) {
    const t = useT();
    if (step === "pick_preset") {
        // The picker carries its own "Use" / "Edit" / "Start blank"
        // affordances per card; rendering Back/Next here would just
        // be noise. Suppress the footer entirely on this step.
        return null;
    }
    if (step === "run") {
        return (
            <div
                style={{
                    display: "flex",
                    justifyContent: "flex-end",
                    paddingTop: space[2],
                    borderTop: `1px solid ${palette.border}`,
                }}
            >
                <Button onClick={onFinish} data-testid="enroll-wizard-finish">
                    {t(arrived ? "prepare:arrived.open" : "enrollment:wizard.done")}
                </Button>
            </div>
        );
    }
    return (
        <div
            style={{
                display: "flex",
                justifyContent: "space-between",
                alignItems: "center",
                paddingTop: space[2],
                borderTop: `1px solid ${palette.border}`,
            }}
        >
            <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={onBack}
                disabled={isFirst}
            >
                {t("common:actions.back")}
            </Button>
            <div style={{ display: "flex", gap: space[2] }}>
                {step === "review" ? (
                    <Button
                        type="button"
                        size="sm"
                        disabled={!canGenerate} loading={submitting}
                        onClick={onGenerate}
                        data-testid="enroll-wizard-generate"
                    >
                        {t("enrollment:form.generate")}
                    </Button>
                ) : (
                    <Button
                        type="button"
                        size="sm"
                        disabled={!canNext}
                        onClick={onNext}
                        data-testid="enroll-wizard-next"
                    >
                        {t("enrollment:wizard.next")}
                    </Button>
                )}
            </div>
        </div>
    );
}
