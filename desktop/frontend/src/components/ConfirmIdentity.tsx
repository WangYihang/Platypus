import { useEffect, useState } from "react";

import { SignInCodeField, useSignInCode } from "@/components/CodeField";
import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import PasswordAgain from "@/components/PasswordAgain";
import { lazyPart, withoutSpinner } from "@/components/lazyPart";
import { Input } from "@/components/ui/input";
import { useT, withTexts } from "@/i18n";
import { statusOf } from "@/lib/apiError";
import { getSession } from "@/lib/auth";
import { passkeysWorkHere } from "@/lib/passkeysHere";
import { type Question, askWith, wantsProof, withSignInProof } from "@/lib/proof";

const ProveWithPasskey = withoutSpinner(lazyPart(withTexts(() => import("@/components/ProveWithPasskey"), "account")));

// ConfirmIdentity asks for the password of the account, and for a code if the
// server wants one, when withProof needs them. Mount it once per layout.
export default function ConfirmIdentity() {
    const [question, setQuestion] = useState<Question>();
    useEffect(() => askWith(setQuestion), []);
    return question && <Ask question={question} onDone={() => setQuestion(undefined)} />;
}

function Ask({ question, onDone }: { question: Question; onDone: () => void }) {
    const t = useT();
    const [password, setPassword] = useState("");
    const [proof, setProof] = useState<string>();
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
            description={t("common:confirmIdentity.description")}
            submitLabel={t("common:confirmIdentity.submit")}
            submitDisabled={!(password || proof) || !step.ready}
            onSubmit={confirm}
            stays
            data-testid="confirm-identity"
        >
            <PasswordAgain proof={proof} onProof={setProof}>
                <Field label={t("common:confirmIdentity.password")}>
                    <Input type="password" autoComplete="current-password" autoFocus value={password} onChange={(e) => setPassword(e.target.value)} />
                </Field>
            </PasswordAgain>
            {step.needed && <SignInCodeField step={step} />}
            {passkeysWorkHere(getSession()?.serverURL) && <ProveWithPasskey question={question} onDone={onDone} />}
        </FormDialog>
    );
}
