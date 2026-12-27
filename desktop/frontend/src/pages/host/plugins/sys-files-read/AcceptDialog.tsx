import { useState } from "react";
import { toast } from "sonner";

import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import { Textarea } from "@/components/ui/textarea";
import { spaced } from "@/lib/nouns";
import { useT } from "@/i18n";

// AcceptDialog takes changes as wanted, with a note for later.
export default function AcceptDialog({
    what,
    accept,
    onClose,
    onAccepted,
}: {
    /** What is accepted: a file's change, or how many changes. */
    what: string;
    accept: (note: string) => Promise<{ accepted: number }>;
    onClose: () => void;
    onAccepted: () => void;
}) {
    const t = useT();
    const [note, setNote] = useState("");
    return (
        <FormDialog
            open
            onOpenChange={onClose}
            title={t("collected:integrity.accept.title", { what: spaced(what) })}
            description={t("collected:integrity.accept.why")}
            submitLabel={t("collected:integrity.accept.do")}
            onSubmit={async (here) => {
                const { accepted } = await accept(note.trim());
                toast.success(t("collected:integrity.accept.done", { count: accepted }));
                onAccepted();
                if (here()) onClose();
            }}
        >
            <Field label={t("collected:integrity.note")} hint={t("collected:integrity.accept.noteHint")}>
                <Textarea value={note} maxLength={500} rows={2} onChange={(e) => setNote(e.target.value)} />
            </Field>
        </FormDialog>
    );
}
