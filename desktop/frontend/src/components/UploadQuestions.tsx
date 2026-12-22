import { useSyncExternalStore } from "react";

import ConfirmDialog from "@/components/ConfirmDialog";
import RelativeTime from "@/components/RelativeTime";
import { formatBytes } from "@/lib/format";
import { firstQuestion, onQuestionsChange } from "@/lib/uploadQuestions";

/** Asks whether an upload may replace a file, on whichever page the user is. */
export default function UploadQuestions() {
    const q = useSyncExternalStore(onQuestionsChange, firstQuestion);
    if (!q) return null;
    const name = q.path.split("/").pop();
    return (
        <ConfirmDialog
            open
            // Only the first answer counts: this also runs after onConfirm.
            onOpenChange={(open) => !open && q.answer(false)}
            title={q.changed ? `${name} changed during the upload. Replace it?` : `Replace ${name}?`}
            description={
                <>
                    <span className="font-mono break-all">{q.path}</span> is on the host already
                    {q.target && (
                        <>
                            {" "}
                            ({formatBytes(q.target.size)}, changed <RelativeTime value={q.target.modified_at} />)
                        </>
                    )}
                    .
                </>
            }
            confirmLabel="Replace"
            destructive
            onConfirm={() => q.answer(true)}
        />
    );
}
