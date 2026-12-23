import DataList from "@/components/DataList";
import Mono from "@/components/Mono";
import SecretDialog from "@/components/SecretDialog";
import { type IssueAccountPATResponse } from "@/lib/api";
import { fromNow } from "@/lib/time";
import CopyBlock from "@/components/CopyBlock";
import { useT } from "@/i18n";

interface Props {
    result: IssueAccountPATResponse | null;
    onClose: () => void;
}

export default function IssuedAccountPATDialog({ result, onClose }: Props) {
    const t = useT();
    return (
        <SecretDialog
            open={result !== null}
            title={t("account:tokens.issued.title")}
            description={t("account:tokens.issued.description")}
            onSaved={onClose}
        >
            {result && (
                <>
                    <CopyBlock text={result.token} />
                    <DataList
                        items={[
                            { label: t("common:labels.name"), value: result.name },
                            { label: t("account:tokens.scopes"), value: <Mono>{result.scopes.join(" ")}</Mono> },
                            { label: t("account:tokens.expires"), value: fromNow(result.expires_at) },
                        ]}
                    />
                </>
            )}
        </SecretDialog>
    );
}
