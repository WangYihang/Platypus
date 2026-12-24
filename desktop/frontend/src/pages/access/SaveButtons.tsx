import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";

import InlineError from "@/components/InlineError";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { ApiError } from "@/lib/apiError";

export interface SaveProps {
    save: (text: string) => Promise<unknown>;
    saveLabel: string;
    back: { to: string; label: string };
    /** Loads the state of now, after somebody else has saved, or throws. */
    reload?: () => unknown;
}

// SaveButtons save the text as it is written.
export default function SaveButtons({ text, ready, save, saveLabel, back, reload }: SaveProps & { text: string; ready: boolean }) {
    const t = useT();
    const [busy, setBusy] = useState(false);
    const [failed, setFailed] = useState<{ error: unknown; text: string } | null>(null);
    const [reloading, setReloading] = useState(false);
    // State would come too late for a second click.
    const running = useRef(false);
    const message = useRef<HTMLDivElement>(null);
    const meanwhile = failed?.error instanceof ApiError && failed.error.code === "changed_meanwhile";
    // The button was disabled and has lost the focus.
    useEffect(() => {
        if (failed) message.current?.focus();
    }, [failed]);

    async function submit() {
        if (running.current) return;
        running.current = true;
        setBusy(true);
        setFailed(null);
        try {
            await save(text);
        } catch (error) {
            setFailed({ error, text });
        } finally {
            running.current = false;
            setBusy(false);
        }
    }

    async function loadAgain() {
        setReloading(true);
        try {
            await reload?.();
            // The page is new, and the button gone.
            document.getElementById("main")?.focus();
        } catch (error) {
            setFailed({ error, text });
        } finally {
            setReloading(false);
        }
    }

    return (
        <>
            <div ref={message} tabIndex={-1} className="outline-none empty:hidden">
            {meanwhile ? (
                <Alert
                    tone="warning"
                    title={t("access:meanwhile")}
                    action={
                        <Button type="button" size="sm" variant="outline" loading={reloading} onClick={() => void loadAgain()}>
                            {t("access:reload")}
                        </Button>
                    }
                >
                    {t("access:meanwhileNote")}
                </Alert>
            ) : (
                // Another text may be right.
                <InlineError error={failed?.text === text ? failed.error : null} />
            )}
            </div>
            <div className="flex flex-wrap gap-2">
                <Button type="button" disabled={!ready} loading={busy} onClick={() => void submit()}>
                    {saveLabel}
                </Button>
                <Button asChild variant="outline">
                    <Link to={back.to}>{t("common:actions.cancel")}</Link>
                </Button>
            </div>
        </>
    );
}
