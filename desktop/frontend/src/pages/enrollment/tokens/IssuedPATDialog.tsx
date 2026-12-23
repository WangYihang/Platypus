import SecretDialog from "@/components/SecretDialog";
import { type IssueEnrollmentTokenResponse } from "@/lib/api";
import CopyBlock from "@/components/CopyBlock";
import { useT } from "@/i18n";

interface Props {
    result: IssueEnrollmentTokenResponse | null;
    onClose: () => void;
}

export default function IssuedPATDialog({ result, onClose }: Props) {
    const t = useT();
    return (
        <SecretDialog
            open={result !== null}
            title={t("enrollment:token.issued")}
            description={t("enrollment:token.once")}
            onSaved={onClose}
        >
            <CopyBlock text={result?.token ?? ""} />
        </SecretDialog>
    );
}
