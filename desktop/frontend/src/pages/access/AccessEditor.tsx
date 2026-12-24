import { type ReactNode, useEffect, useMemo, useState } from "react";

import Card from "@/components/Card";
import PageShell from "@/components/PageShell";
import ViewTabs from "@/components/ViewTabs";
import { useT } from "@/i18n";
import type { AccessProblem, AccessTargetQuery } from "@/lib/api";

import { type AccessDocument, readDocument, writeDocument } from "./document";
import PermissionsForm from "./PermissionsForm";
import { fitsForm, problemText, projectAt } from "./problems";
import type { SaveProps } from "./SaveButtons";
import SidePanel from "./SidePanel";
import TextView from "./TextView";
import { useAccessCheck } from "./useAccessCheck";
import type { AccessData } from "./useAccessData";

export type Change = (part: Partial<AccessDocument>) => void;

interface Props extends SaveProps {
    kind: AccessDocument["kind"];
    /** What is changed; without it, something new is made. */
    target?: AccessTargetQuery;
    /** The document to begin with. */
    start: string;
    data: AccessData;
    title: string;
    subtitle: ReactNode;
    /** About the document as a whole, above both views. */
    notice?: ReactNode;
    docsURL: string;
    /** The fields that only this kind has. seen is the user's own address, as
     *  the server sees it. */
    fields: (doc: AccessDocument, change: Change, seen: string | undefined) => ReactNode;
    /** Cards above the fields. */
    before?: (doc: AccessDocument, change: Change) => ReactNode;
    /** What else can be done with the document, below the buttons. */
    extra?: (doc: AccessDocument) => ReactNode;
}

// AccessEditor edits a role or a token, as a form or as JSON. There is one
// state, the text; the form reads it and writes it anew.
export default function AccessEditor(props: Props) {
    const { kind, target, start, data, title, subtitle, notice, back, fields, before } = props;
    const t = useT();
    const [text, setText] = useState(start);
    const [asText, setAsText] = useState(false);
    const check = useAccessCheck(text, target ?? { kind });
    const doc = useMemo(() => readDocument(text, kind, data.all), [text, kind, data.all]);
    const problems = check.current ? check.answer?.problems : undefined;
    const formFits = doc !== null && fitsForm(problems ?? []);
    useUnsaved(text !== start);

    const change: Change = (part) => doc && setText(writeDocument({ ...doc, ...part }));
    const explain = (p: AccessProblem) => problemText(p, (path) => projectAt(path, doc, data.projectNames));

    return (
        <PageShell
            back={back}
            title={title}
            subtitle={asText ? t("access:sameThing") : subtitle}
            tabs={
                <ViewTabs
                    value={asText ? "json" : "form"}
                    onChange={(v) => (v === "json" || formFits) && setAsText(v === "json")}
                    options={[
                        { value: "form", label: t("access:form") },
                        { value: "json", label: t("access:json") },
                    ]}
                />
            }
        >
            <div className="grid max-w-280 items-start gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]">
                <div className="grid min-w-0 gap-4">
                    {notice}
                    {asText || !doc ? (
                        <TextView {...props} text={text} onChange={setText} problems={problems} explain={explain} />
                    ) : (
                        <>
                            {before?.(doc, change)}
                            <Card>
                                <div className="grid gap-4">{fields(doc, change, check.answer?.seen_address)}</div>
                            </Card>
                            <PermissionsForm
                                levels={data.levels}
                                permissions={doc.permissions}
                                held={data.held}
                                describe={data.describe}
                                server={doc.is_global === true || doc.projects === "all"}
                                onChange={(permissions) => change({ permissions })}
                            />
                        </>
                    )}
                </div>
                <SidePanel
                    {...props}
                    text={text}
                    doc={doc}
                    asText={asText}
                    formFits={formFits}
                    check={check}
                    explain={explain}
                />
            </div>
        </PageShell>
    );
}

/** Asks before the browser leaves a page with changes. */
function useUnsaved(unsaved: boolean) {
    useEffect(() => {
        if (!unsaved) return;
        const ask = (e: BeforeUnloadEvent) => e.preventDefault();
        window.addEventListener("beforeunload", ask);
        return () => window.removeEventListener("beforeunload", ask);
    }, [unsaved]);
}
