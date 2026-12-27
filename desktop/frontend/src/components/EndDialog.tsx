import { useState } from "react";

import EndField from "@/components/EndField";
import FormDialog from "@/components/FormDialog";
import { useT } from "@/i18n";

interface Props {
    user: string;
    project: string;
    endsAt: string | undefined;
    /** The end of whoever changes it, if their own access ends. */
    max?: string;
    /** null: it has no end any more. */
    onSave: (endsAt: string | null) => Promise<void>;
    onClose: () => void;
}

// EndDialog changes when a member's access ends. Mount it to open it.
export default function EndDialog({ user, project, endsAt, max, onSave, onClose }: Props) {
    const t = useT();
    const [end, setEnd] = useState(endsAt);
    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && onClose()}
            title={t("common:end.title", { user, project })}
            description={t("common:end.what", { user })}
            onSubmit={async (here) => {
                await onSave(end ?? null);
                if (here()) onClose();
            }}
        >
            <EndField value={end} onChange={setEnd} max={max} />
            <p className="text-sm text-text-muted">{t("common:end.lastAdmin")}</p>
        </FormDialog>
    );
}
