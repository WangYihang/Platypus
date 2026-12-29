import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";

import { SignInCodeField, useSignInCode } from "@/components/CodeField";
import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import PasswordAgain from "@/components/PasswordAgain";
import { lazyPart, withoutSpinner } from "@/components/lazyPart";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useT, withTexts } from "@/i18n";
import { listPasskeys } from "@/lib/api/passkeys";
import { statusOf } from "@/lib/apiError";
import { getSession } from "@/lib/auth";
import { passkeysWorkHere } from "@/lib/passkeysHere";
import { type Question, askWith, wantsProof, withSignInProof } from "@/lib/proof";
import { qk } from "@/lib/queryKeys";

const ProveWithPasskey = withoutSpinner(lazyPart(withTexts(() => import("@/components/ProveWithPasskey"), "account")));

// ConfirmIdentity asks who is there when withProof needs that: for a passkey if
// the user has one for this address, else for the password of the account, and
// for a code if the server wants one. Mount it once per page.
export default function ConfirmIdentity() {
    const [question, setQuestion] = useState<Question>();
    useEffect(() => askWith(setQuestion), []);
    return question && <Choose question={question} onDone={() => setQuestion(undefined)} />;
}

interface AskProps {
    question: Question;
    onDone: () => void;
}

function Choose(props: AskProps) {
    const here = passkeysWorkHere(getSession()?.serverURL);
    const { data, isLoading } = useQuery({ queryKey: qk.passkeys(), queryFn: listPasskeys, retry: false, enabled: here });
    if (isLoading) return null;
    return <Ask {...props} hasPasskey={here && !!data?.passkeys.some((p) => p.usable && p.host === location.hostname)} />;
}

function Ask({ question, onDone, hasPasskey }: AskProps & { hasPasskey: boolean }) {
    const t = useT();
    const [password, setPassword] = useState("");
    const [proof, setProof] = useState<string>();
    const [byPasskey, setByPasskey] = useState(hasPasskey);
    const step = useSignInCode();

    async function confirm() {
        try {
            await withSignInProof(proof, () => question.answer({ account_password: password, code: step.given }));
        } catch (e) {
            if (step.refused(e)) return;
            // Too many tries (429) are about the password as well.
            if (wantsProof(e) || statusOf(e) === 429) {
                setProof(undefined); // it may be too old
                throw e;
            }
            question.giveUp(e);
        }
        onDone();
    }

    return (
        <FormDialog
            open
            onOpenChange={() => {
                question.giveUp();
                onDone();
            }}
            title={t("common:confirmIdentity.title")}
            description={t(question.about === "token" ? "common:confirmIdentity.forToken" : "common:confirmIdentity.description")}
            submitLabel={t("common:confirmIdentity.submit")}
            submitDisabled={!(password || proof) || !step.ready}
            onSubmit={byPasskey ? undefined : confirm}
            cancelLabel={t("common:actions.cancel")}
            stays
            data-testid="confirm-identity"
        >
            {byPasskey ? (
                <div className="grid gap-2">
                    <ProveWithPasskey question={question} onDone={onDone} />
                    <Button type="button" variant="ghost" className="w-full" onClick={() => setByPasskey(false)}>
                        {t("common:confirmIdentity.usePassword")}
                    </Button>
                </div>
            ) : (
                <>
                    <PasswordAgain proof={proof} onProof={setProof}>
                        <Field label={t("common:confirmIdentity.password")}>
                            <Input type="password" autoComplete="current-password" autoFocus value={password} onChange={(e) => setPassword(e.target.value)} />
                        </Field>
                    </PasswordAgain>
                    {step.needed && <SignInCodeField step={step} />}
                    {hasPasskey && (
                        <Button type="button" variant="ghost" className="w-full" onClick={() => setByPasskey(true)}>
                            {t("common:confirmIdentity.usePasskey")}
                        </Button>
                    )}
                </>
            )}
        </FormDialog>
    );
}
