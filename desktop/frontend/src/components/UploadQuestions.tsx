import { useEffect, useSyncExternalStore } from "react";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import RelativeTime from "@/components/RelativeTime";
import { useSenders } from "@/components/TransferControls";
import { formatBytes } from "@/lib/format";
import { isSending, isUploading } from "@/lib/upload-senders";
import { firstQuestion, onQuestionsChange } from "@/lib/uploadQuestions";
import { t } from "@/i18n";
import Trans from "@/i18n/Trans";

const HINT_KEY = "platypus.uploads.phone-hint";

/** Says once that a phone stops the pages of a locked screen. */
function phoneHint() {
    if (!window.matchMedia("(pointer: coarse)").matches || localStorage.getItem(HINT_KEY)) return;
    localStorage.setItem(HINT_KEY, "1");
    toast.info(t("transfers:phoneHint"), {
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
    const size = q.target ? formatBytes(q.target.size) : "";
    const parts = {
        path: <span className="font-mono break-all" />,
        time: <RelativeTime value={q.target?.modified_at ?? ""} />,
    };
    return (
        <ConfirmDialog
            open
            // Only the first answer counts: this also runs after onConfirm.
            onOpenChange={(open) => !open && q.answer(false)}
            title={q.changed ? t("transfers:replace.titleChanged", { name: name! }) : t("transfers:replace.title", { name: name! })}
            description={
                link ? (
                    <Trans k="transfers:replace.link" values={{ path: q.path, link, size }} parts={parts} />
                ) : q.target ? (
                    <Trans k="transfers:replace.existsWith" values={{ path: q.path, size }} parts={parts} />
                ) : (
                    <Trans k="transfers:replace.exists" values={{ path: q.path }} parts={parts} />
                )
            }
            confirmLabel={t("transfers:actions.replace")}
            destructive
            onConfirm={() => q.answer(true)}
        />
    );
}
