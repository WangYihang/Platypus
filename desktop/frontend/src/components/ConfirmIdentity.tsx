import { useEffect, useState } from "react";

import { lazyPart, withoutSpinner } from "@/components/lazyPart";
import { withTexts } from "@/i18n";
import { type Question, askWith } from "@/lib/proof";

const ConfirmQuestion = withoutSpinner(
    lazyPart(withTexts(() => import("@/components/ConfirmQuestion"), "account"), ({ question, onDone }) => ({
        open: true,
        onOpenChange: () => {
            question.giveUp();
            onDone();
        },
    })),
);

// ConfirmIdentity asks who is there when withProof needs that: for a passkey if
// the user has one for this address, else for the password of the account, and
// for a code if the server wants one. Mount it once per page.
export default function ConfirmIdentity() {
    const [question, setQuestion] = useState<Question>();
    useEffect(() => askWith(setQuestion), []);
    return question && <ConfirmQuestion question={question} onDone={() => setQuestion(undefined)} />;
}
