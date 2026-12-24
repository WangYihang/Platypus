import { type ReactNode, type SyntheticEvent, useState } from "react";

import CopyBlock from "@/components/CopyBlock";
import DataList from "@/components/DataList";
import Field from "@/components/Field";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import UsageBar from "@/components/UsageBar";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useLanguage, useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import type { Restore } from "@/lib/api/restore";
import { websiteGuideURL } from "@/lib/guideLinks";
import { formatBytes } from "@/lib/format";
import { humanizeError } from "@/lib/humanizeError";
import { palette } from "@/layout/theme";

import type { RestoreView } from "./useRestore";

const PRINT_KEK = "platypus-server restore --print-kek platypus.tar.gz.age";
const LOGS = "docker compose logs platypus-server\njournalctl -u platypus-server";

type View<Step> = Extract<RestoreView, { step: Step }>;

// Help is only there for who has signed in.
export function GuideLink({ children }: { children?: ReactNode }) {
    return <a href={websiteGuideURL(useLanguage(), "backup")} target="_blank" rel="noopener noreferrer" className="underline underline-offset-2">{children}</a>;
}
const code = <code />;

export function Working({ children }: { children: string }) {
    return <StateView state="loading" text={children} />;
}

export function Uploading({ view, onUnlock, onCancel }: { view: View<"uploading">; onUnlock: (password: string) => void; onCancel: () => void }) {
    const t = useT();
    return (
        <div className="flex flex-col gap-4">
            <div role="status" className="flex flex-col gap-1.5 text-sm">
                <span>{t("onboarding:restore.uploading", { sent: formatBytes(view.sent), size: formatBytes(view.size) })}</span>
                <UsageBar value={(100 * view.sent) / view.size} width={240} color={palette.textSecondary} label={t("onboarding:restore.title")} />
            </div>
            {view.waiting && <Alert tone="warning">{t("onboarding:restore.waiting")}</Alert>}
            {view.wrongPassword ? <PasswordAgain onUnlock={onUnlock} onCancel={onCancel} /> : <Cancel onCancel={onCancel} />}
        </div>
    );
}

function Cancel({ onCancel }: { onCancel: () => void }) {
    const t = useT();
    return <Button type="button" variant="outline" className="self-start" onClick={onCancel}>{t("common:actions.cancel")}</Button>;
}

function PasswordAgain({ onUnlock, onCancel }: { onUnlock: (password: string) => void; onCancel: () => void }) {
    const t = useT();
    const [password, setPassword] = useState("");
    const submit = (e: SyntheticEvent) => {
        e.preventDefault();
        onUnlock(password);
    };
    return (
        <form className="flex flex-col gap-4" onSubmit={submit}>
            <Field label={t("onboarding:restore.password")} error={t("onboarding:restore.wrongPassword")}>
                <Input type="password" autoComplete="off" autoFocus value={password} onChange={(e) => setPassword(e.target.value)} aria-invalid />
            </Field>
            <div className="flex justify-between gap-2">
                <Cancel onCancel={onCancel} />
                <Button type="submit" disabled={!password}>{t("onboarding:restore.unlock")}</Button>
            </div>
        </form>
    );
}

export function Ready({ restore: { about }, onConfirm, onCancel }: { restore: Restore; onConfirm: () => void; onCancel: () => void }) {
    const t = useT();
    return (
        <div className="flex flex-col gap-4">
            <Alert tone="success" title={t("onboarding:restore.ready")} />
            {about && (
                <DataList
                    items={[
                        { label: t("onboarding:restore.version"), value: about.version },
                        { label: t("onboarding:restore.made"), value: <RelativeTime value={about.at} /> },
                        { label: t("onboarding:restore.hosts"), value: about.hosts },
                        { label: t("onboarding:restore.accounts"), value: about.users },
                    ]}
                />
            )}
            <Alert tone="warning">{t("onboarding:restore.oldServer")}</Alert>
            <p className="text-sm text-text-secondary"><Trans k="onboarding:restore.replace" parts={{ code }} /></p>
            <div className="flex flex-wrap justify-between gap-2">
                <Cancel onCancel={onCancel} />
                <Button onClick={onConfirm}>{t("onboarding:restore.confirm")}</Button>
            </div>
        </div>
    );
}

export function Restoring({ slow }: { slow: boolean }) {
    const t = useT();
    return (
        <div className="flex flex-col gap-4">
            <Working>{t("onboarding:restore.restoring")}</Working>
            {slow && (
                <>
                    <Alert tone="warning">{t("onboarding:restore.slow")}</Alert>
                    <CopyBlock text={LOGS} />
                    <Button variant="outline" className="self-start" onClick={() => window.location.reload()}>{t("onboarding:restore.reload")}</Button>
                </>
            )}
        </div>
    );
}

export function Failed({ view: { restore, error, ended, restarted }, onAgain }: { view: View<"failed">; onAgain: () => void }) {
    const t = useT();
    const problem = restore?.problem;
    return (
        <div className="flex flex-col gap-4">
            <Alert tone="danger" title={t("onboarding:restore.failedTitle")}>
                {ended && !restarted && t("onboarding:restore.ended")}
                {!ended && (problem && problem !== "failed" && problem !== "wrong_password"
                    ? <Trans k={`onboarding:restore.problem.${problem}`} values={{ version: restore.about?.version ?? "" }} parts={{ guide: <GuideLink /> }} />
                    : restore?.error ?? humanizeError(error))}
            </Alert>
            {problem === "other_key" && <CopyBlock text={PRINT_KEK} />}
            <p className="text-sm text-text-secondary">
                {restarted ? <Trans k="onboarding:restore.newSecret" parts={{ code }} /> : t("onboarding:restore.unchanged")}
            </p>
            <Button className="self-start" onClick={onAgain}>{t("onboarding:restore.again")}</Button>
        </div>
    );
}
