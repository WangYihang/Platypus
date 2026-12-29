import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useLocation, useNavigate, useParams } from "react-router-dom";
import { toast } from "sonner";

import ConfirmIdentity from "@/components/ConfirmIdentity";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { t, useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { type AccessSeen, changeToken, createToken, getTokenDocument, type IssueAccountPATResponse } from "@/lib/api";
import { ApiError } from "@/lib/apiError";
import { qk } from "@/lib/queryKeys";
import AccessEditor, { type Change } from "@/pages/access/AccessEditor";
import { type AccessDocument, NEW_TOKEN, writeDocument } from "@/pages/access/document";
import { asDay } from "@/pages/access/Summary";
import { SAVED } from "@/layout/LeaveGuard";
import { type AccessData, useAccessData } from "@/pages/access/useAccessData";

import IssuedAccountPATDialog from "../IssuedAccountPATDialog";
import { TOKENS_PATH } from "./paths";
import { LinkNotice, ShareLink } from "./LinkParts";
import TemplateCard from "./TemplateCard";
import TokenFields from "./TokenFields";
import SecretCard from "./SecretCard";
import UseCard from "./UseCard";
import { endsSoon } from "./endsSoon";
import { documentFromLink } from "./tokenLink";

// TokenPage makes a token, or changes the one in the address.
export default function TokenPage() {
    const { tokenID } = useParams();
    const { hash } = useLocation();
    const { data, error, retry } = useAccessData("token");
    if (!data) return <StateView state="loading" error={error} onRetry={retry} />;
    return (
        <>
            {tokenID ? <ChangeToken key={tokenID} id={tokenID} data={data} /> : <NewToken data={data} link={hash} />}
            <ConfirmIdentity />
        </>
    );
}

function useCommon(data: AccessData) {
    const t = useT();
    return {
        kind: "token" as const,
        data,
        back: { to: TOKENS_PATH, label: t("account:tokens.title") },
        guide: "accessJSON" as const,
        fields: (doc: AccessDocument, change: Change, seen: AccessSeen | undefined) => (
            <TokenFields doc={doc} change={change} data={data} seen={seen} />
        ),
    };
}

function NewToken({ data, link }: { data: AccessData; link: string }) {
    const t = useT();
    const navigate = useNavigate();
    const queryClient = useQueryClient();
    // The secret is in this state only, and gone with the page. Another link
    // fills in the form again, but does not take the secret away.
    const [issued, setIssued] = useState<IssueAccountPATResponse | null>(null);
    const linked = link ? documentFromLink(link, data.all, data.levels.server) : undefined;
    return (
        <>
            <AccessEditor
                key={link}
                {...useCommon(data)}
                start={writeDocument(linked?.doc ?? NEW_TOKEN)}
                notice={linked !== undefined && <LinkNotice linked={linked} />}
                before={(doc, change) => (
                    <TemplateCard data={data} permissions={doc.permissions} onChange={(permissions) => change({ permissions })} />
                )}
                secret={issued !== null}
                extra={(doc) => doc.permissions.length > 0 && <ShareLink doc={doc} />}
                title={t("account:tokens.new.title")}
                subtitle={t("account:tokens.new.subtitle")}
                saveLabel={t("account:tokens.issue")}
                save={async (text) => {
                    setIssued(await createToken(text));
                    void queryClient.invalidateQueries({ queryKey: ["accountPATs"] });
                }}
            />
            <IssuedAccountPATDialog result={issued} onClose={() => void navigate(TOKENS_PATH, SAVED)} />
        </>
    );
}

// The server says in English that the token is revoked or expired.
function sayOver(e: unknown): never {
    throw e instanceof ApiError && e.code === "conflict" ? new Error(t("account:tokens.edit.over")) : e;
}

function ChangeToken({ id, data }: { id: string; data: AccessData }) {
    const t = useT();
    const navigate = useNavigate();
    const queryClient = useQueryClient();
    const common = useCommon(data);
    const [issued, setIssued] = useState<IssueAccountPATResponse | null>(null);
    const [newEnd, setNewEnd] = useState<string>();
    // Read once: a later state would take away what is being edited.
    const token = useQuery({
        queryKey: qk.tokenDocument(id),
        queryFn: () => getTokenDocument(id).catch(sayOver),
        staleTime: Infinity,
        gcTime: 0,
    });
    if (!token.data) return <StateView state="loading" error={token.error} onRetry={token.refetch} />;
    const { value, etag } = token.data;
    const end = newEnd ?? value.expires_at;
    const renewed = (now: IssueAccountPATResponse) => {
        setIssued(now);
        setNewEnd(now.expires_at);
    };
    return (
        <>
            <AccessEditor
                {...common}
                key={etag}
                target={{ token: id }}
                secret={issued !== null}
                notice={
                    endsSoon(end) && (
                        <Alert tone="warning">
                            <Trans k="account:tokens.edit.soon" parts={{ time: <RelativeTime value={end} /> }} />
                        </Alert>
                    )
                }
                extra={() => <SecretCard id={id} old={value.old_secret} end={end} fixedEnd={!(value.document as unknown as AccessDocument).permissions?.length} onIssued={renewed} />}
                before={(doc, change) =>
                    value.permission_use && (
                        <UseCard
                            use={value.permission_use}
                            permissions={doc.permissions}
                            describe={data.describe}
                            onChange={(permissions) => change({ permissions })}
                        />
                    )
                }
                start={writeDocument(value.document as unknown as AccessDocument)}
                title={t("account:tokens.edit.title", { name: value.name })}
                subtitle={t("account:tokens.edit.subtitle", { date: asDay(new Date(end)) })}
                saveLabel={t("common:actions.save")}
                save={async (text) => {
                    await changeToken(id, text, etag).catch(sayOver);
                    toast.success(t("account:tokens.edit.saved"));
                    void queryClient.invalidateQueries({ queryKey: ["accountPATs"] });
                    void navigate(TOKENS_PATH, SAVED);
                }}
                reload={() => token.refetch({ throwOnError: true })}
            />
            <IssuedAccountPATDialog result={issued} renewed onClose={() => setIssued(null)} />
        </>
    );
}
