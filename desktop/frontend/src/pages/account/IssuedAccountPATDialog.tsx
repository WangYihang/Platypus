import DataList from "@/components/DataList";
import Mono from "@/components/Mono";
import SecretDialog from "@/components/SecretDialog";
import { type IssueAccountPATResponse } from "@/lib/api";
import { fromNow } from "@/lib/time";
import CopyBlock from "@/components/CopyBlock";

interface Props {
    result: IssueAccountPATResponse | null;
    onClose: () => void;
}

export default function IssuedAccountPATDialog({ result, onClose }: Props) {
    return (
        <SecretDialog
            open={result !== null}
            title="Token issued"
            description="It can never be retrieved again — issue a new one if you lose it."
            onSaved={onClose}
        >
            {result && (
                <>
                    <CopyBlock text={result.token} />
                    <DataList
                        items={[
                            { label: "Name", value: result.name },
                            { label: "Scopes", value: <Mono>{result.scopes.join(" ")}</Mono> },
                            { label: "Expires", value: fromNow(result.expires_at) },
                        ]}
                    />
                </>
            )}
        </SecretDialog>
    );
}
