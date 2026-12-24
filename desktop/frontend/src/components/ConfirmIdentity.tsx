import { useEffect, useState } from "react";

import { SignInCodeField, useSignInCode } from "@/components/CodeField";
import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";
import { statusOf } from "@/lib/apiError";
import { type Question, askWith, wantsProof } from "@/lib/proof";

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
    const step = useSignInCode();

    async function confirm() {
        try {
            await question.answer({ account_password: password, code: step.given });
        } catch (e) {
            if (step.refused(e)) return;
            // Too many tries (429) are about the password as well.
            if (wantsProof(e) || statusOf(e) === 429) throw e;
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
            submitDisabled={!password || !step.ready}
            onSubmit={confirm}
            data-testid="confirm-identity"
        >
            <Field label={t("common:confirmIdentity.password")}>
                <Input type="password" autoComplete="current-password" autoFocus value={password} onChange={(e) => setPassword(e.target.value)} />
            </Field>
            {step.needed && <SignInCodeField step={step} />}
        </FormDialog>
    );
}
