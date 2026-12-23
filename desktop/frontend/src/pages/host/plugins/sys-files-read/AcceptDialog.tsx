import { useState } from "react";
import { toast } from "sonner";

import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import { Textarea } from "@/components/ui/textarea";
import { plural } from "@/pages/fleet/agentUpgrades";

// AcceptDialog takes changes as wanted, with a note for later.
export default function AcceptDialog({
    what,
    accept,
    onClose,
    onAccepted,
}: {
    /** What is accepted: a path, or how many changes. */
    what: string;
    accept: (note: string) => Promise<{ accepted: number }>;
    onClose: () => void;
    onAccepted: () => void;
}) {
    const [note, setNote] = useState("");
    return (
        <FormDialog
            open
            onOpenChange={onClose}
            title={`Accept ${what}`}
            description="Later scans compare with the file as it is now. Nothing changes on the host."
            submitLabel="Accept"
            onSubmit={async () => {
                const { accepted } = await accept(note.trim());
                toast.success(`${plural(accepted, "change")} accepted`);
                onAccepted();
                onClose();
            }}
        >
            <Field label="Note" hint="Why this is fine, such as a ticket number. Optional.">
                <Textarea value={note} maxLength={500} rows={2} onChange={(e) => setNote(e.target.value)} />
            </Field>
        </FormDialog>
    );
}
