import SecretDialog from "@/components/SecretDialog";
import { type IssueEnrollmentTokenResponse } from "@/lib/api";
import CopyBlock from "@/components/CopyBlock";

interface Props {
    result: IssueEnrollmentTokenResponse | null;
    onClose: () => void;
}

export default function IssuedPATDialog({ result, onClose }: Props) {
    return (
        <SecretDialog
            open={result !== null}
            title="Enrollment token issued"
            description="The server keeps only a hash and cannot show the token again."
            onSaved={onClose}
        >
            <CopyBlock text={result?.token ?? ""} />
        </SecretDialog>
    );
}
