import type { ReactNode } from "react";

import Card from "@/components/Card";
import { Alert } from "@/components/ui/alert";
import { useT } from "@/i18n";
import type { AccessProblem, AccessTargetQuery } from "@/lib/api";
import { cn } from "@/lib/cn";

import Changes from "./Changes";
import { type AccessDocument, readDocument } from "./document";
import Findings from "./Findings";
import SaveButtons, { type SaveProps } from "./SaveButtons";
import Summary from "./Summary";
import type { CheckedText } from "./useAccessCheck";
import type { AccessData } from "./useAccessData";

interface Props extends SaveProps {
    target?: AccessTargetQuery;
    start: string;
    text: string;
    /** Null while the text is nothing the form can show. */
    doc: AccessDocument | null;
    data: AccessData;
    title: string;
    asText: boolean;
    formFits: boolean;
    check: CheckedText;
    explain: (problem: AccessProblem) => string;
    extra?: (doc: AccessDocument) => ReactNode;
}

/** Whether saving an older token makes its permissions count, also without a change. */
const makesScopesBind = (check: CheckedText) => check.answer?.warnings.some((w) => w.code === "scopes_bind") ?? false;

// SidePanel says what the document does, or changes, and what is wrong with
// it; then it can be saved.
export default function SidePanel(props: Props) {
    const { target, start, text, doc, data, asText, check, explain } = props;
    const t = useT();
    const problems = check.current ? check.answer?.problems : undefined;
    const changed = text !== start;
    // Without a doc there is no summary, and nobody saves what they were not told.
    const ready = doc !== null && problems?.length === 0 && (!target || changed || makesScopesBind(check));
    return (
        <aside className="grid min-w-0 gap-4 lg:sticky lg:top-0">
            {/* While the server reads the text, this is about the one before. */}
            <Live busy={!check.current}>
                <About {...props} changed={changed} />
            </Live>
            {asText && !props.formFits && problems && <Alert>{t("access:jsonOff")}</Alert>}
            <Findings
                text={text}
                check={check}
                asText={asText}
                allPermissions={data.all}
                explain={explain}
                exec={check.answer?.added.includes("hosts:exec") ?? false}
                hostUser={doc?.host_user}
            />
            <SaveButtons {...props} ready={ready} />
            {doc && props.extra?.(doc)}
        </aside>
    );
}

/** What is in it is read out when it has settled. */
const Live = ({ busy, children }: { busy: boolean; children: ReactNode }) => (
    <div className={cn("grid gap-4", busy && "opacity-60")} aria-live="polite" aria-busy={busy}>
        {children}
    </div>
);

function About({ target, start, doc, data, title, check, changed }: Props & { changed: boolean }) {
    const t = useT();
    const { levels, held, describe, projectNames } = data;
    if (target) {
        const before = readDocument(start, "role" in target ? "role" : "token", data.all);
        return (
            <Card header={t("access:changes")}>
                <Changes answer={check.answer} changed={changed} before={before} after={doc} describe={describe} projectNames={projectNames} />
            </Card>
        );
    }
    return (
        doc && (
            <Card header={doc.name || title}>
                <Summary doc={doc} levels={levels} held={held} describe={describe} projectNames={projectNames} from={check.answer?.addresses_added} />
            </Card>
        )
    );
}
