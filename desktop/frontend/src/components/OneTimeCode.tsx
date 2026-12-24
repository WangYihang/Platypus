import CopyBlock from "@/components/CopyBlock";
import { useT } from "@/i18n";
import { codeWithServer, pageAddress } from "@/lib/clientSetup";

// OneTimeCode shows a code to paste into platypus-cli while it works, how long
// that is (useSecondsLeft), and which server the command must name.
export default function OneTimeCode({ code, left }: { code: string; left: number }) {
    const t = useT();
    return (
        <>
            {left > 0 && (
                <div data-testid="one-time-code">
                    <CopyBlock text={codeWithServer(code)} />
                    <p className="mt-2 text-sm">{t("common:code.server", { server: pageAddress() })}</p>
                </div>
            )}
            <span className="text-xs text-text-muted">
                {left > 0 ? t("common:code.left", { seconds: left }) : t("common:code.over")}
            </span>
        </>
    );
}
