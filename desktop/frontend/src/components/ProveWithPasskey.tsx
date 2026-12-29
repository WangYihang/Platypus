import { useState } from "react";
import { useQuery } from "@tanstack/react-query";

import InlineError from "@/components/InlineError";
import { Button } from "@/components/ui/button";
import { listPasskeys, passkeyProof } from "@/lib/api/passkeys";
import { wantsProof, type Question } from "@/lib/proof";
import { ceremony } from "@/lib/ceremony";
import { qk } from "@/lib/queryKeys";
import { useT } from "@/i18n";

// ProveWithPasskey answers in place of the password and the code, for a user
// who has a passkey for this address.
export default function ProveWithPasskey({ question, onDone }: { question: Question; onDone: () => void }) {
    const t = useT();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<unknown>();
    const { data } = useQuery({ queryKey: qk.passkeys(), queryFn: listPasskeys, retry: false });
    if (!data?.passkeys.some((p) => p.usable && p.host === location.hostname)) return null;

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
            <Button type="button" variant="outline" className="w-full" loading={busy} onClick={() => void prove()}>
                {t("account:passkeys.use")}
            </Button>
            <InlineError error={error} />
        </>
    );
}
