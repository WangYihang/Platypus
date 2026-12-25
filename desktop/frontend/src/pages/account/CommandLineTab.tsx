import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link, useSearchParams } from "react-router-dom";

import Card from "@/components/Card";
import CertificateDownload from "@/components/CertificateDownload";
import CopyBlock from "@/components/CopyBlock";
import Field from "@/components/Field";
import InlineError from "@/components/InlineError";
import OneTimeCode from "@/components/OneTimeCode";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { type IssueCLICodeResponse, getAccess, getMCPInfo, issueCLICode, listMyPermissions } from "@/lib/api";
import { loginCommand } from "@/lib/clientSetup";
import { nth } from "@/lib/list";
import type { Permission, PermissionAccess } from "@/lib/permissions";
import { qk } from "@/lib/queryKeys";
import { useSecondsLeft } from "@/lib/useSecondsLeft";
import PermissionMatrix from "@/pages/admin/access-control/PermissionMatrix";

// What the commands of platypus-cli need: host, alert and task list, alert
// ack, problem list, exec and terminal, cp, forward, plugin install.
const NEEDED: readonly Permission[] = [
    "hosts:read",
    "alerts:ack",
    "inventory:read",
    "hosts:exec",
    "files:read",
    "files:write",
    "tunnels:open",
    "plugins:manage",
];
const DAYS = 90;
const NAME_LENGTH = 100;

// neededPermissions are those of NEEDED that the user has in some project.
async function neededPermissions(): Promise<PermissionAccess[]> {
    const [all, held] = await Promise.all([getAccess(), listMyPermissions()]);
    return all.permissions.filter((p) => held.includes(p.slug) && (NEEDED as readonly string[]).includes(p.slug));
}

// CommandLineTab signs platypus-cli in: its command opens this page, and takes
// the code that it gives.
export default function CommandLineTab() {
    const t = useT();
    const needed = useQuery({ queryKey: qk.cliPermissions(), queryFn: neededPermissions });
    // It knows the server's address and certificate.
    const setup = useQuery({ queryKey: qk.mcpInfo(), queryFn: getMCPInfo });
    if (!needed.data || !setup.data) {
        const failed = needed.error ? needed : setup;
        return <StateView state="loading" error={failed.error} onRetry={failed.refetch} />;
    }
    const ca = setup.data.ca_pem;
    return (
        <Card header={t("layout:user.cli")}>
            <div className="grid gap-4">
                <p className="text-sm text-text-secondary">{t("account:cli.what")}</p>
                {ca && (
                    <>
                        <p className="text-sm text-text-secondary">{t("common:saveCertificate")}</p>
                        <CertificateDownload pem={ca} />
                    </>
                )}
                <CopyBlock text={loginCommand(setup.data)} />
                {needed.data.length === 0 ? <Alert tone="warning">{t("account:cli.nothing")}</Alert> : <SignIn needed={needed.data} />}
            </div>
        </Card>
    );
}

function SignIn({ needed }: { needed: PermissionAccess[] }) {
    const t = useT();
    const [params] = useSearchParams();
    // The address may only name the token. What it may do is chosen here.
    const [name, setName] = useState((params.get("name") || "platypus-cli").slice(0, NAME_LENGTH));
    const [scopes, setScopes] = useState(() => new Set(needed.map((p) => p.slug)));
    const [issued, setIssued] = useState<IssueCLICodeResponse | null>(null);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<unknown>(null);
    const left = useSecondsLeft(issued);

    async function get() {
        setBusy(true);
        setError(null);
        setIssued(null);
        try {
            setIssued(await issueCLICode({ name: name.trim(), scopes: [...scopes], ttl_seconds: DAYS * 24 * 60 * 60 }));
        } catch (e) {
            setError(e);
        } finally {
            setBusy(false);
        }
    }

    // A code keeps what was chosen for it, so a change needs a new one.
    const change = <T,>(set: (value: T) => void) => (value: T) => {
        set(value);
        setIssued(null);
    };
    return (
        <>
            <Field label={t("account:cli.name")} hint={t("account:cli.nameHint")}>
                <Input value={name} maxLength={NAME_LENGTH} disabled={busy} onChange={(e) => change(setName)(e.target.value)} />
            </Field>
            <fieldset disabled={busy}>
                <PermissionMatrix
                    label={t("account:cli.may")}
                    permissions={needed.map((p) => ({ ...p, resource: nth(p.slug.split(":"), 0) }))}
                    selected={scopes}
                    onChange={change(setScopes)}
                />
            </fieldset>
            <p className="text-sm text-text-secondary">
                <Trans k="account:cli.end" values={{ days: DAYS }} parts={{ tokens: <Link to="/account/tokens" className="underline underline-offset-2" /> }} />
            </p>
            <Alert tone="warning">{t("account:cli.warning")}</Alert>
            {issued && <OneTimeCode code={issued.code} left={left} />}
            <InlineError error={error} />
            {left === 0 && (
                <Button className="w-fit" loading={busy} disabled={!name.trim() || scopes.size === 0} onClick={() => void get()}>
                    {t(issued ? "common:code.again" : "common:code.get")}
                </Button>
            )}
        </>
    );
}
