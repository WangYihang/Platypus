import CopyButton from "@/components/CopyButton";
import SecretDialog from "@/components/SecretDialog";
import { Button } from "@/components/ui/button";
import { saveBlob } from "@/lib/saveBlob";
import { useT } from "@/i18n";

// RecoveryCodesDialog shows new recovery codes, once.
export default function RecoveryCodesDialog({ codes, onSaved }: { codes: string[]; onSaved: () => void }) {
    const t = useT();
    const text = codes.join("\n");
    return (
        <SecretDialog
            open
            title={t("account:secondFactor.codes.title")}
            description={t("account:secondFactor.codes.description")}
            onSaved={onSaved}
        >
            <p className="text-sm text-text-secondary">{t("account:secondFactor.codes.where")}</p>
            <ul
                className="grid gap-x-6 gap-y-1 rounded-md border border-border bg-rail p-3 font-mono text-sm sm:grid-cols-2"
                data-testid="recovery-codes"
            >
                {codes.map((code) => (
                    <li key={code}>{code}</li>
                ))}
            </ul>
            <div className="flex flex-wrap gap-2">
                <CopyButton text={text} />
                <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={() => saveBlob(new Blob([`${text}\n`], { type: "text/plain" }), "platypus-recovery-codes.txt")}
                >
                    {t("account:secondFactor.codes.file")}
                </Button>
            </div>
        </SecretDialog>
    );
}
