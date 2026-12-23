import { useMemo, useState } from "react";

import { useResetOnOpen } from "@/lib/useOnValueChange";
import { useT } from "@/i18n";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

import {
    ServerProfile,
    addServer,
    defaultServerURL,
    hostnameFromURL,
    normaliseURL,
} from "../lib/servers";
import {
    PublicServerInfo,
    bootstrap,
    forgetAndRemoveServer,
    login,
    probeServer,
    switchServer,
    InvalidCredentialsError,
} from "../lib/auth";
import { showAdminCreatedToast } from "../lib/bootstrapToast";
import FormDialog from "@/components/FormDialog";
import Field from "@/components/Field";
import { Alert } from "@/components/ui/alert";

interface Props {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    onAdded?: (profile: ServerProfile) => void;
}

type Phase = "probe" | "login" | "bootstrap";

// AddServerDialog is the lightweight counterpart to the full-page
// onboarding wizard. Same flow (URL → probe → login or bootstrap),
// but rendered inside a dialog for users who already have one or
// more servers saved.
export default function AddServerDialog({ open, onOpenChange, onAdded }: Props) {
    const [phase, setPhase] = useState<Phase>("probe");
    const t = useT();

    // Shared fields across phases
    const [url, setUrl] = useState(defaultServerURL());
    const [name, setName] = useState("");
    const [probeInfo, setProbeInfo] = useState<PublicServerInfo | null>(null);

    // Login
    const [username, setUsername] = useState("");
    const [password, setPassword] = useState("");
    const [wrongLogin, setWrongLogin] = useState(false);

    // Bootstrap
    const [secret, setSecret] = useState("");
    const [wrongSecret, setWrongSecret] = useState(false);
    const [bootstrapUsername, setBootstrapUsername] = useState("admin");
    const [bootstrapPassword, setBootstrapPassword] = useState("");

    useResetOnOpen(open, () => {
        setPhase("probe");
        setProbeInfo(null);
        setUsername("");
        setPassword("");
        setWrongLogin(false);
        setSecret("");
        setWrongSecret(false);
        setBootstrapPassword("");
        setBootstrapUsername("admin");
    });

    const displayName = useMemo(
        () => name.trim() || (url ? hostnameFromURL(url) : ""),
        [name, url],
    );

    // A failure is thrown to FormDialog, which shows it. A refused login or
    // secret goes to its field instead.
    async function doProbe() {
        const info = await probeServer(url);
        setProbeInfo(info);
        setPhase(info.admin_bootstrapped ? "login" : "bootstrap");
    }

    async function finish(profile: ServerProfile) {
        onAdded?.(profile);
        await switchServer(profile.id);
        toast.success(t("layout:addServer.connected", { name: profile.name }));
        onOpenChange(false);
    }

    async function doLogin() {
        setWrongLogin(false);
        const profile = addServer({ name: displayName, url });
        try {
            await login(profile, username, password);
            await finish(profile);
        } catch (err) {
            forgetAndRemoveServer(profile.id);
            if (!(err instanceof InvalidCredentialsError)) throw err;
            setWrongLogin(true);
        }
    }

    async function doBootstrap() {
        setWrongSecret(false);
        const profile = addServer({ name: displayName, url });
        try {
            await bootstrap(profile, secret, bootstrapUsername, bootstrapPassword);
            onAdded?.(profile);
            await switchServer(profile.id);
            showAdminCreatedToast();
            onOpenChange(false);
        } catch (err) {
            forgetAndRemoveServer(profile.id);
            if (!(err instanceof InvalidCredentialsError)) throw err;
            setWrongSecret(true);
        }
    }

    const submit = {
        probe: { label: t("layout:addServer.submitProbe"), run: doProbe, ready: !!url },
        login: { label: t("layout:addServer.submitLogin"), run: doLogin, ready: !!username && !!password },
        bootstrap: {
            label: t("layout:addServer.submitBootstrap"),
            run: doBootstrap,
            ready: !!secret && !!bootstrapUsername && !!bootstrapPassword,
        },
    }[phase];

    return (
        <FormDialog
            open={open}
            onOpenChange={onOpenChange}
            title={t("layout:addServer.title")}
            description={t("layout:addServer.description")}
            submitLabel={submit.label}
            submitDisabled={!submit.ready}
            onSubmit={submit.run}
            extraActions={
                phase !== "probe" && (
                    <Button type="button" variant="outline" onClick={() => setPhase("probe")}>
                        {t("common:actions.back")}
                    </Button>
                )
            }
        >
            {phase !== "probe" && probeInfo && (
                <Alert tone="success">
                    {t("layout:addServer.connectedHint", {
                        url: normaliseURL(url),
                        state: probeInfo.admin_bootstrapped
                            ? t("layout:addServer.stateLogin")
                            : t("layout:addServer.stateBootstrap"),
                    })}
                </Alert>
            )}

            {phase === "probe" && (
                <>
                    <Field label={t("common:labels.serverUrl")}>
                        <Input
                            data-testid="add-server-url"
                            value={url}
                            onChange={(e) => setUrl(e.target.value)}
                            placeholder="http://127.0.0.1:7331"
                            autoFocus
                        />
                    </Field>
                    <Field label={t("common:labels.displayName")}>
                        <Input
                            data-testid="add-server-name"
                            value={name}
                            onChange={(e) => setName(e.target.value)}
                            placeholder={hostnameFromURL(url)}
                        />
                    </Field>
                </>
            )}

            {phase === "login" && (
                <>
                    <Field label={t("common:labels.username")}>
                        <Input
                            data-testid="add-server-username"
                            autoFocus
                            value={username}
                            onChange={(e) => setUsername(e.target.value)}
                        />
                    </Field>
                    <Field
                        label={t("common:labels.password")}
                        error={wrongLogin && t("common:errors.wrongCredentials")}
                    >
                        <Input
                            data-testid="add-server-password"
                            type="password"
                            value={password}
                            onChange={(e) => setPassword(e.target.value)}
                            aria-invalid={wrongLogin}
                        />
                    </Field>
                </>
            )}

            {phase === "bootstrap" && (
                <>
                    <Field
                        label={t("onboarding:bootstrap.secretLabel")}
                        error={wrongSecret && t("common:errors.wrongBootstrapSecret")}
                    >
                        <Input
                            autoFocus
                            type="password"
                            value={secret}
                            onChange={(e) => setSecret(e.target.value)}
                            aria-invalid={wrongSecret}
                        />
                    </Field>
                    <Field label={t("onboarding:bootstrap.adminUsername")}>
                        <Input
                            value={bootstrapUsername}
                            onChange={(e) => setBootstrapUsername(e.target.value)}
                        />
                    </Field>
                    <Field label={t("onboarding:bootstrap.adminPassword")}>
                        <Input
                            type="password"
                            value={bootstrapPassword}
                            onChange={(e) => setBootstrapPassword(e.target.value)}
                        />
                    </Field>
                </>
            )}
        </FormDialog>
    );
}
