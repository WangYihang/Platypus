import CopyBlock from "@/components/CopyBlock";
import GuideLink from "@/components/GuideLink";
import SecretDialog from "@/components/SecretDialog";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import type { CreatedJoinKey } from "@/lib/api";

// JoinKeyDialog shows a new key, this once, and the two ways to give it to a host.
export default function JoinKeyDialog({ made, onClose }: { made: CreatedJoinKey | null; onClose: () => void }) {
    const t = useT();
    const key = made?.text ?? "";
    return (
        <SecretDialog open={made !== null} title={t("enrollment:joinKey.made")} description={t("enrollment:joinKey.madeHint")} onSaved={onClose}>
            <section className="grid min-w-0 gap-1.5">
                <h3 className="text-sm font-medium">{t("enrollment:joinKey.onHost")}</h3>
                {/* i18n-ignore: a shell command */}
                <CopyBlock text={`platypus-agent join ${key}`} />
            </section>
            <section className="grid min-w-0 gap-1.5">
                <h3 className="text-sm font-medium">{t("enrollment:joinKey.inImage")}</h3>
                <CopyBlock text={key} />
                <p className="text-xs text-text-muted">
                    <Trans k="enrollment:joinKey.inImageHint" parts={{ code: <code />, guide: <GuideLink guide="joinKey" /> }} />
                </p>
            </section>
        </SecretDialog>
    );
}
