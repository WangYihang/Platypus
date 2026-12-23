import { useEffect, useSyncExternalStore } from "react";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import RelativeTime from "@/components/RelativeTime";
import { useSenders } from "@/components/TransferControls";
import { formatBytes } from "@/lib/format";
import { isSending, isUploading } from "@/lib/upload-senders";
import { firstQuestion, onQuestionsChange } from "@/lib/uploadQuestions";

const HINT_KEY = "platypus.uploads.phone-hint";

/** Says once that a phone stops the pages of a locked screen. */
function phoneHint() {
    if (!window.matchMedia("(pointer: coarse)").matches || localStorage.getItem(HINT_KEY)) return;
    localStorage.setItem(HINT_KEY, "1");
    toast.info("An upload stops while the phone is locked or shows another app, and goes on when you come back.", {
        duration: 10_000,
    });
}

/** What uploads need from the user, on whichever page the user is: whether
 *  they may replace a file, and to stay. */
export default function UploadQuestions() {
    useSenders();
    const uploading = isUploading();
    const sending = isSending();
    useEffect(() => {
        if (sending) phoneHint();
    }, [sending]);
    useEffect(() => {
        if (!uploading) return;
        const ask = (e: BeforeUnloadEvent) => e.preventDefault();
        window.addEventListener("beforeunload", ask);
        return () => window.removeEventListener("beforeunload", ask);
    }, [uploading]);
    const q = useSyncExternalStore(onQuestionsChange, firstQuestion);
    if (!q) return null;
    const name = q.path.split("/").pop();
    const link = q.target?.link_to;
    const about = q.target && (
        <>
            {" "}
            ({formatBytes(q.target.size)}, changed <RelativeTime value={q.target.modified_at} />)
        </>
    );
    return (
        <ConfirmDialog
            open
            // Only the first answer counts: this also runs after onConfirm.
            onOpenChange={(open) => !open && q.answer(false)}
            title={q.changed ? `${name} changed during the upload. Replace it?` : `Replace ${name}?`}
            description={
                link ? (
                    <>
                        <span className="font-mono break-all">{q.path}</span> is a link: this replaces{" "}
                        <span className="font-mono break-all">{link}</span>
                        {about}.
                    </>
                ) : (
                    <>
                        <span className="font-mono break-all">{q.path}</span> is on the host already
                        {about}.
                    </>
                )
            }
            confirmLabel="Replace"
            destructive
            onConfirm={() => q.answer(true)}
        />
    );
}
