import { useState } from "react";

import InlineError from "@/components/InlineError";
import { Button } from "@/components/ui/button";
import { passkeyProof } from "@/lib/api/passkeys";
import { wantsProof, type Question } from "@/lib/proof";
import { ceremony } from "@/lib/ceremony";
import { useT } from "@/i18n";

// ProveWithPasskey answers in place of the password and the code. Whoever shows
// it knows that the user has a passkey for this address.
export default function ProveWithPasskey({ question, onDone }: { question: Question; onDone: () => void }) {
    const t = useT();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<unknown>();

    async function prove() {
        setBusy(true);
        setError(undefined);
        try {
            const [{ signWithPasskey }, options] = await Promise.all([ceremony(), passkeyProof()]);
            const passkey = await signWithPasskey(options);
            await question.answer({ passkey }).catch((e: unknown) => {
                if (wantsProof(e)) throw e;
                question.giveUp(e);
            });
            onDone();
        } catch (e) {
            setError(e);
            setBusy(false);
        }
    }

    return (
        <>
            <Button type="button" autoFocus className="w-full" loading={busy} onClick={() => void prove()}>
                {t("account:passkeys.use")}
            </Button>
            <InlineError error={error} />
        </>
    );
}
