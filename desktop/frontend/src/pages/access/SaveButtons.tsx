import { useState } from "react";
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
    /** Loads the state of now, after somebody else has saved. */
    reload?: () => unknown;
}

// SaveButtons save the text as it is written.
export default function SaveButtons({ text, ready, save, saveLabel, back, reload }: SaveProps & { text: string; ready: boolean }) {
    const t = useT();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<unknown>(null);

    async function submit() {
        setBusy(true);
        setError(null);
        try {
            await save(text);
        } catch (e) {
            setError(e);
        } finally {
            setBusy(false);
        }
    }

    return (
        <>
            {error instanceof ApiError && error.code === "changed_meanwhile" ? (
                <Alert
                    tone="warning"
                    title={t("access:meanwhile")}
                    action={
                        <Button type="button" size="sm" variant="outline" onClick={() => reload?.()}>
                            {t("access:reload")}
                        </Button>
                    }
                >
                    {t("access:meanwhileNote")}
                </Alert>
            ) : (
                <InlineError error={error} />
            )}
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
