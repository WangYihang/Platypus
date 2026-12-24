import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate, useParams } from "react-router-dom";
import { toast } from "sonner";

import Field from "@/components/Field";
import NumberInput from "@/components/NumberInput";
import StateView from "@/components/StateView";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";
import { changeToken, createToken, getTokenDocument, type IssueAccountPATResponse } from "@/lib/api";
import { ACCESS_JSON_DOCS_URL } from "@/lib/docsLinks";
import { qk } from "@/lib/queryKeys";
import AccessEditor from "@/pages/access/AccessEditor";
import { type AccessDocument, NEW_TOKEN, writeDocument } from "@/pages/access/document";
import { asDay, dayIn } from "@/pages/access/Summary";
import { type AccessData, useAccessData } from "@/pages/access/useAccessData";

import IssuedAccountPATDialog from "../IssuedAccountPATDialog";
import { TOKENS_PATH } from "./paths";
import ProjectsField from "./ProjectsField";

// TokenPage makes a token, or changes the one in the address.
export default function TokenPage() {
    const { tokenID } = useParams();
    const { data, error, retry } = useAccessData("token");
    if (!data) return <StateView state="loading" error={error} onRetry={retry} />;
    return tokenID ? <ChangeToken key={tokenID} id={tokenID} data={data} /> : <NewToken data={data} />;
}

function useCommon(data: AccessData) {
    const t = useT();
    return {
        kind: "token" as const,
        data,
        back: { to: TOKENS_PATH, label: t("account:tokens.title") },
        docsURL: ACCESS_JSON_DOCS_URL,
        fields: (doc: AccessDocument, change: (part: Partial<AccessDocument>) => void) => (
            <TokenFields doc={doc} change={change} data={data} />
        ),
    };
}

function NewToken({ data }: { data: AccessData }) {
    const t = useT();
    const navigate = useNavigate();
    const queryClient = useQueryClient();
    // The secret is in this state only, and gone with the page.
    const [issued, setIssued] = useState<IssueAccountPATResponse | null>(null);
    return (
        <>
            <AccessEditor
                {...useCommon(data)}
                start={writeDocument(NEW_TOKEN)}
                title={t("account:tokens.new.title")}
                subtitle={t("account:tokens.new.subtitle")}
                saveLabel={t("account:tokens.issue")}
                save={async (text) => {
                    setIssued(await createToken(text));
                    void queryClient.invalidateQueries({ queryKey: ["accountPATs"] });
                }}
            />
            <IssuedAccountPATDialog result={issued} onClose={() => void navigate(TOKENS_PATH)} />
        </>
    );
}

function ChangeToken({ id, data }: { id: string; data: AccessData }) {
    const t = useT();
    const navigate = useNavigate();
    const queryClient = useQueryClient();
    const common = useCommon(data);
    // Read once: a later state would take away what is being edited.
    const token = useQuery({
        queryKey: qk.tokenDocument(id),
        queryFn: () => getTokenDocument(id),
        staleTime: Infinity,
        gcTime: 0,
    });
    if (!token.data) return <StateView state="loading" error={token.error} onRetry={token.refetch} />;
    const { value, etag } = token.data;
    return (
        <AccessEditor
            {...common}
            key={etag}
            target={{ token: id }}
            start={writeDocument(value.document as unknown as AccessDocument)}
            title={t("account:tokens.edit.title", { name: value.name })}
            subtitle={t("account:tokens.edit.subtitle", { date: asDay(new Date(value.expires_at)) })}
            saveLabel={t("common:actions.save")}
            save={async (text) => {
                await changeToken(id, text, etag);
                toast.success(t("account:tokens.edit.saved"));
                void queryClient.invalidateQueries({ queryKey: ["accountPATs"] });
                void navigate(TOKENS_PATH);
            }}
            reload={token.refetch}
        />
    );
}

function TokenFields({ doc, change, data }: { doc: AccessDocument; change: (part: Partial<AccessDocument>) => void; data: AccessData }) {
    const t = useT();
    const days = doc.expires_in_days;
    return (
        <>
            <div className="grid items-start gap-4 sm:grid-cols-2">
                <Field label={t("common:labels.name")}>
                    <Input
                        placeholder={t("account:tokens.new.example")}
                        value={doc.name}
                        onChange={(e) => change({ name: e.target.value })}
                    />
                </Field>
                {/* Only a new token has it. */}
                {days !== undefined && (
                    <Field label={t("account:tokens.new.days")} hint={days > 0 && t("access:summary.ends", { date: dayIn(days) })}>
                        <NumberInput
                            min={1}
                            max={365}
                            value={days || undefined}
                            onChange={(n) => change({ expires_in_days: Math.min(365, Math.max(0, Math.trunc(n ?? 0))) })}
                        />
                    </Field>
                )}
            </div>
            <Field label={t("common:labels.descriptionOptional")}>
                <Input
                    value={doc.description ?? ""}
                    onChange={(e) => change({ description: e.target.value || undefined })}
                />
            </Field>
            <ProjectsField projects={data.projects} value={doc.projects} onChange={(projects) => change({ projects })} />
        </>
    );
}
