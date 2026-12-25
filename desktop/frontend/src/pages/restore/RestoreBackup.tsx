import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";

import WebsiteGuideLink from "@/components/WebsiteGuideLink";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { probeServer } from "@/lib/auth";
import { qk } from "@/lib/queryKeys";

import { StepHeading } from "../onboarding/common";
import RestoreForm from "./RestoreForm";
import { Failed, Ready, Restoring, Uploading, Working } from "./RestoreProgress";
import { useRestore } from "./useRestore";

interface Props {
    url: string;
    secret: string;
    onBack: () => void;
    onSignIn: () => void;
}

// RestoreBackup sets up a new server from a backup instead of a first admin.
export default function RestoreBackup({ url, secret, onBack, onSignIn }: Props) {
    const t = useT();
    const { view, start, unlock, confirm, reset } = useRestore(url);

    return (
        <div className="flex flex-col gap-4" data-testid="restore-backup">
            <StepHeading title={t("onboarding:restore.title")} subtitle={t("onboarding:restore.subtitle")} />
            {view.step === "form" && (
                <WhereItCan url={url} onBack={onBack}>
                    <RestoreForm secret={secret} wrongSecret={view.wrongSecret} error={view.error} onBack={onBack} onSubmit={start} />
                </WhereItCan>
            )}
            {view.step === "uploading" && <Uploading view={view} onUnlock={unlock} onCancel={reset} />}
            {view.step === "checking" && <Working>{t("onboarding:restore.checking")}</Working>}
            {view.step === "ready" && <Ready restore={view.restore} onConfirm={confirm} onCancel={reset} />}
            {view.step === "restoring" && <Restoring slow={view.slow} />}
            {view.step === "failed" && <Failed view={view} server={url} onAgain={reset} />}
            {view.step === "done" && (
                <>
                    <Alert tone="success" title={t("onboarding:restore.doneTitle")}>{t("onboarding:restore.done")}</Alert>
                    <Button className="self-start" onClick={onSignIn}>{t("onboarding:restore.signIn")}</Button>
                </>
            )}
        </div>
    );
}

/** WhereItCan shows its children unless the server says that it takes no backup. */
function WhereItCan({ url, onBack, children }: { url: string; onBack: () => void; children: ReactNode }) {
    const t = useT();
    const { data } = useQuery({ queryKey: qk.authInfo(url), queryFn: () => probeServer(url), retry: false });
    if (!data || data.can_restore) return children;
    return (
        <>
            <Alert tone="warning">
                <Trans k={data.admin_bootstrapped ? "onboarding:restore.hasAccounts" : "onboarding:restore.postgres"} parts={{ guide: <WebsiteGuideLink guide="backup" server={url} /> }} />
            </Alert>
            <Button variant="outline" className="self-start" onClick={onBack}>{t("common:actions.back")}</Button>
        </>
    );
}
