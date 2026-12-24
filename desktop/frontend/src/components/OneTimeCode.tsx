import CopyBlock from "@/components/CopyBlock";
import { useT } from "@/i18n";

// OneTimeCode shows a code to paste elsewhere while it works, and how long
// that is (useSecondsLeft).
export default function OneTimeCode({ code, left }: { code: string; left: number }) {
    const t = useT();
    return (
        <>
            {left > 0 && (
                <div data-testid="one-time-code">
                    <CopyBlock text={code} />
                </div>
            )}
            <span className="text-xs text-text-muted">
                {left > 0 ? t("common:code.left", { seconds: left }) : t("common:code.over")}
            </span>
        </>
    );
}
