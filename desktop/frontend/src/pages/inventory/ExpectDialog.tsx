import { useState } from "react";
import { toast } from "sonner";

import CheckboxLabel from "@/components/CheckboxLabel";
import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";
import { type Problem, type ProblemKey, expectProblem, unexpectProblem } from "@/lib/api";
import type { StillHere } from "@/components/useAction";

interface Props {
    projectID: string;
    /** Without a host the mark is for all of them. */
    of: ProblemKey;
    /** Its name in a sentence. */
    what: string;
    /** The mark it has, to take back. */
    expected?: Problem["expected"];
    /** An example of a reason. */
    example?: string;
    close: () => void;
    done: () => void;
}

/** Marks a problem or a vulnerability as expected, or takes the mark back. */
export default function ExpectDialog({ projectID, of, what, expected, example, close, done }: Props) {
    const t = useT();
    const { host_id, kind, item, problem } = of;
    const [note, setNote] = useState("");
    const [everywhere, setEverywhere] = useState(!host_id);
    const onAll = { kind, item, problem };
    const save = async (here: StillHere) => {
        if (expected) await unexpectProblem(projectID, expected.everywhere ? onAll : { ...onAll, host_id });
        else await expectProblem(projectID, everywhere ? onAll : { ...onAll, host_id }, note.trim());
        toast.success(t(expected ? "problems:mark.undone" : "problems:mark.done"));
        if (here()) close();
        done();
    };
    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && close()}
            title={t(expected ? "problems:mark.undoTitle" : "problems:mark.do")}
            description={t(
                !expected ? "problems:mark.description" : expected.everywhere ? "problems:mark.undoAll" : "problems:mark.undoHost",
                { what },
            )}
            submitLabel={t(expected ? "problems:mark.undoSubmit" : "problems:mark.do")}
            onSubmit={save}
        >
            {!expected && (
                <>
                    <Field label={t("problems:mark.why")} hint={t("problems:mark.whyHint")}>
                        <Input
                            placeholder={example ?? t("problems:mark.whyExample")}
                            value={note}
                            maxLength={500}
                            onChange={(e) => setNote(e.target.value)}
                            autoFocus
                        />
                    </Field>
                    <CheckboxLabel checked={everywhere} onChange={setEverywhere} disabled={!host_id}>
                        {t("problems:mark.everywhere")}
                    </CheckboxLabel>
                </>
            )}
        </FormDialog>
    );
}
