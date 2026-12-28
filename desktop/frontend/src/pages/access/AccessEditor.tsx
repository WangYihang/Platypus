import { type ReactNode, useMemo, useState } from "react";

import Card from "@/components/Card";
import { useUnsaved } from "@/components/unsaved";
import PageShell from "@/components/PageShell";
import ViewTabs from "@/components/ViewTabs";
import { useT } from "@/i18n";
import type { AccessProblem, AccessSeen, AccessTargetQuery } from "@/lib/api";
import type { Guide } from "@/lib/docsLinks";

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
    guide: Guide;
    /** The fields that only this kind has. seen is the user's own address, as
     *  the server sees it. */
    fields: (doc: AccessDocument, change: Change, seen: AccessSeen | undefined) => ReactNode;
    /** Cards above the fields. */
    before?: (doc: AccessDocument, change: Change) => ReactNode;
    /** What else can be done with the document, below the buttons. */
    extra?: (doc: AccessDocument) => ReactNode;
    /** Whether a new secret is shown, which is gone with the page. */
    secret?: boolean;
}

// AccessEditor edits a role or a token, as a form or as JSON. There is one
// state, the text; the form reads it and writes it anew.
export default function AccessEditor(props: Props) {
    const { kind, target, start, data, title, subtitle, notice, back, fields, before, secret = false } = props;
    const t = useT();
    const [text, setText] = useState(start);
    useUnsaved(secret || text !== start, { secret });
    const check = useAccessCheck(text, target ?? { kind });
    const doc = useMemo(() => readDocument(text, kind, data.all), [text, kind, data.all]);
    const problems = check.current ? check.answer?.problems : undefined;
    const formFits = doc !== null && fitsForm(problems ?? []);
    const [asText, show] = useView(check.current, formFits);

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
                    onChange={show}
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
                                <div className="grid gap-4">{fields(doc, change, check.answer)}</div>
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

/** Whether the text is shown, and how to change that. The form waits until the
 *  server has read the text: of a field that is there twice it would lose one. */
function useView(read: boolean, formFits: boolean) {
    const [view, setView] = useState<"form" | "json" | "back">("form");
    if (view === "back" && read) setView(formFits ? "form" : "json");
    const asText = view !== "form";
    const show = (to: "form" | "json") => setView(to === "form" && asText ? "back" : to);
    return [asText, show] as const;
}
