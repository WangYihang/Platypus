import { Suspense, useEffect, useSyncExternalStore } from "react";
import { toast } from "sonner";

import { asDialog, lazyPart } from "@/components/lazyPart";
import { isSending, isUploading } from "@/lib/upload-senders";
import { firstQuestion, onQuestionsChange } from "@/lib/uploadQuestions";
import { useSenders } from "@/lib/useMoving";
import { t, withTexts } from "@/i18n";

const ReplaceDialog = lazyPart(withTexts(() => import("./ReplaceDialog"), "transfers"), asDialog);

const HINT_KEY = "platypus.uploads.phone-hint";

/** Says once that a phone stops the pages of a locked screen. */
function phoneHint() {
    if (!window.matchMedia("(pointer: coarse)").matches || localStorage.getItem(HINT_KEY)) return;
    localStorage.setItem(HINT_KEY, "1");
    toast.info(t("layout:transfers.phoneHint"), {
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
    return (
        q && (
            <Suspense fallback={null}>
                {/* Only the first answer counts: closing also follows a yes. */}
                <ReplaceDialog question={q} open onOpenChange={(open) => !open && q.answer(false)} />
            </Suspense>
        )
    );
}
