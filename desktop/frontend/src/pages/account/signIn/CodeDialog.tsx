import { useState } from "react";

import CodeField from "@/components/CodeField";
import FormDialog from "@/components/FormDialog";
import { codeRefused, codeRefusedText } from "@/lib/codeRefused";
import { useT } from "@/i18n";

interface Props {
    title: string;
    description: string;
    submitLabel: string;
    destructive?: boolean;
    onClose: () => void;
    onCode: (code: string) => Promise<void>;
}

// CodeDialog confirms a change of the second factor by a code.
export default function CodeDialog({ title, description, submitLabel, destructive, onClose, onCode }: Props) {
    const t = useT();
    const [code, setCode] = useState("");
    const [refused, setRefused] = useState<string>();
    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && onClose()}
            title={title}
            description={description}
            submitLabel={submitLabel}
            submitDisabled={!code}
            destructive={destructive}
            onSubmit={async () => {
                setRefused(undefined);
                try {
                    await onCode(code);
                } catch (e) {
                    if (!codeRefused(e)) throw e;
                    setRefused(codeRefusedText(e));
                }
            }}
        >
            <CodeField value={code} onChange={setCode} error={refused} hint={t("account:secondFactor.orRecoveryCode")} />
        </FormDialog>
    );
}
