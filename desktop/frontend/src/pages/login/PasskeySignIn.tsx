import { useEffect, useState } from "react";

import InlineError from "@/components/InlineError";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { anyPasskey, signInWithPasskey } from "@/lib/passkeySignIn";
import { passkeysWorkHere } from "@/lib/passkeysHere";
import { normaliseURL } from "@/lib/servers";
import { useT } from "@/i18n";

interface Props {
    /** The address in the form. */
    server: string;
    /** Why the password alone did not do. */
    wanted?: string;
    onSignedIn: () => void;
}

// PasskeySignIn is there if somebody has a passkey for this address.
export default function PasskeySignIn({ server, wanted, onSignedIn }: Props) {
    const t = useT();
    const [offered, setOffered] = useState(false);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<unknown>();
    const here = URL.canParse(server) && passkeysWorkHere(server);

    useEffect(() => {
        if (!here) return;
        let gone = false;
        void anyPasskey(location.origin).then((any) => !gone && setOffered(any), () => undefined);
        return () => {
            gone = true;
        };
    }, [here]);

    async function signIn() {
        setBusy(true);
        setError(undefined);
        try {
            await signInWithPasskey(normaliseURL(server));
            onSignedIn();
        } catch (e) {
            setError(e);
        } finally {
            setBusy(false);
        }
    }

    return (
        <>
            {wanted && <Alert tone="info" className="mt-3">{wanted}</Alert>}
            {here && offered && (
                <Button type="button" variant="outline" className="mt-3 w-full" loading={busy} onClick={() => void signIn()}>
                    {t("login:passkey")}
                </Button>
            )}
            <InlineError error={error} className="mt-3" />
        </>
    );
}
