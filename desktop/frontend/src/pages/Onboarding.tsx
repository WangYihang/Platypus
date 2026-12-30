import { useMemo, useState } from "react";
import { useOnValueChange } from "@/lib/useOnValueChange";
import { useT } from "@/i18n";
import { useLocation, useNavigate } from "react-router-dom";
import { toast } from "sonner";

import { useSignInCode } from "@/components/CodeField";
import Card from "../components/Card";
import CenteredPage from "../components/CenteredPage";
import { returnTo } from "../layout/Redirect";
import { font, palette, space } from "../layout/theme";
import { humanizeError } from "../lib/humanizeError";
import {
    ServerProfile,
    addServer,
    defaultServerURL,
    hostnameFromURL,
} from "../lib/servers";
import {
    PublicServerInfo,
    bootstrap,
    forgetAndRemoveServer,
    login,
    probeServer,
    InvalidCredentialsError,
} from "../lib/auth";
import { showAdminCreatedToast } from "../lib/bootstrapToast";
import { longEnough, passwordRefused, tooShort } from "../lib/newPassword";

import BootstrapStep from "./onboarding/BootstrapStep";
import LoginStep from "./onboarding/LoginStep";
import ProbeStep from "./onboarding/ProbeStep";
import WelcomeStep from "./onboarding/WelcomeStep";
import { PROTECT, protectState } from "./onboarding/protect";
import RestoreBackup from "./restore/RestoreBackupPart";
import { ProgressPill } from "./onboarding/common";
import { Button } from "@/components/ui/button";

type Step = "welcome" | "probe" | "login" | "bootstrap" | "restore";

// /onboarding — full-screen first-run wizard. Welcome → Your server
// (URL + probe) → Log in OR First-time setup (chosen from probe response).
// On success the user lands on the page they asked for, else /projects.
export default function Onboarding() {
    const navigate = useNavigate();
    // A link opened in a browser that knows no server yet leads here first.
    const { state } = useLocation();
    const t = useT();
    const [step, setStep] = useState<Step>("welcome");

    const [url, setUrl] = useState(defaultServerURL());
    const [name, setName] = useState("");
    const [probing, setProbing] = useState(false);
    const [probeInfo, setProbeInfo] = useState<PublicServerInfo | null>(null);
    // One state, not two. `probeError` and `lastFailedURL` were the
    // two halves of a single fact — "probing <url> failed with
    // <message>" — and keeping halves in step is what the effect below
    // used to do. As one value, the derivations fall out and there is
    // nothing to synchronise: editing the URL makes both `blocked` and
    // the visible error false because they are computed from it.
    const [failedProbe, setFailedProbe] = useState<{ url: string; message: string } | null>(
        null,
    );
    // URL the last failed probe was attempted with. Continue stays
    // disabled until the user edits the URL.

    const [username, setUsername] = useState("");
    const [password, setPassword] = useState("");
    const [wrongLogin, setWrongLogin] = useState(false);
    const code = useSignInCode();
    const [secret, setSecret] = useState("");
    const [wrongSecret, setWrongSecret] = useState(false);
    const [bootstrapUsername, setBootstrapUsername] = useState("admin");
    const [bootstrapPassword, setBootstrapPassword] = useState("");
    const [refused, setRefused] = useState<string>();
    const shortest = probeInfo?.min_password_length ?? 8;
    const [busy, setBusy] = useState(false);

    const displayName = useMemo(
        () => name.trim() || (url ? hostnameFromURL(url) : ""),
        [name, url],
    );

    // Returning to step 2 clears what the later steps collected.
    useOnValueChange(step, (next) => {
        if (next !== "probe") return;
        setProbeInfo(null);
        setFailedProbe(null);
        setUsername("");
        setPassword("");
        setWrongLogin(false);
        code.reset();
        setSecret("");
        setWrongSecret(false);
        setBootstrapPassword("");
        setRefused(undefined);
    });

    // Derived, so there is no second effect keeping them honest: a
    // failure applies only to the URL it happened to.
    const blocked = failedProbe !== null && failedProbe.url === url;
    const probeError = blocked ? failedProbe.message : null;

    async function doProbe() {
        setProbing(true);
        setProbeInfo(null);
        setFailedProbe(null);
        try {
            const info = await probeServer(url);
            setProbeInfo(info);
            setFailedProbe(null);
            setStep(info.admin_bootstrapped ? "login" : "bootstrap");
        } catch (err) {
            // probeServer throws a humanised ProbeError already.
            const message = err instanceof Error ? err.message : String(err);
            setFailedProbe({ url, message });
        } finally {
            setProbing(false);
        }
    }

    async function finish(profile: ServerProfile) {
        toast.success(t("onboarding:welcomeToast", { name: profile.name }));
        void navigate(returnTo(state), { replace: true });
    }

    async function doLogin() {
        setBusy(true);
        setWrongLogin(false);
        const profile = addServer({ name: displayName, url });
        try {
            await login(profile, username, password, code.given);
            await finish(profile);
        } catch (err) {
            if (err instanceof InvalidCredentialsError) {
                code.reset();
                setWrongLogin(true);
            } else if (!code.refused(err)) toast.error(t("onboarding:login.failed", { error: humanizeError(err) }));
            forgetAndRemoveServer(profile.id);
        } finally {
            setBusy(false);
        }
    }

    async function doBootstrap() {
        if (!longEnough(bootstrapPassword, shortest)) {
            setRefused(tooShort(shortest));
            return;
        }
        setBusy(true);
        setWrongSecret(false);
        const profile = addServer({ name: displayName, url });
        try {
            await bootstrap(profile, secret, bootstrapUsername, bootstrapPassword);
            showAdminCreatedToast();
            void navigate(PROTECT, { replace: true, state: protectState(state) });
        } catch (err) {
            if (err instanceof InvalidCredentialsError) setWrongSecret(true);
            else if (passwordRefused(err)) setRefused(passwordRefused(err));
            else toast.error(t("onboarding:bootstrap.failed", { error: humanizeError(err) }));
            forgetAndRemoveServer(profile.id);
        } finally {
            setBusy(false);
        }
    }

    const totalSteps = 3;
    const stepNumber = step === "welcome" ? 1 : step === "probe" ? 2 : 3;

    return (
        <CenteredPage>
            <ProgressPill step={stepNumber} total={totalSteps} />
            <Card>
                {step === "welcome" && <WelcomeStep onNext={() => setStep("probe")} />}

                {step === "probe" && (
                    <ProbeStep
                        url={url}
                        name={name}
                        probing={probing}
                        probeError={probeError}
                        probeInfo={probeInfo}
                        blocked={blocked}
                        onURL={setUrl}
                        onName={setName}
                        onBack={() => setStep("welcome")}
                        onNext={doProbe}
                    />
                )}

                {step === "login" && probeInfo && (
                    <LoginStep
                        url={url}
                        username={username}
                        password={password}
                        busy={busy}
                        onUsername={setUsername}
                        onPassword={setPassword}
                        wrongLogin={wrongLogin}
                        code={code}
                        onBack={() => setStep("probe")}
                        onSubmit={doLogin}
                    />
                )}

                {step === "bootstrap" && probeInfo && (
                    <BootstrapStep
                        url={url}
                        secret={secret}
                        username={bootstrapUsername}
                        password={bootstrapPassword}
                        busy={busy}
                        wrongSecret={wrongSecret}
                        onSecret={setSecret}
                        onUsername={setBootstrapUsername}
                        refused={refused}
                        shortest={shortest}
                        onPassword={(password) => {
                            setBootstrapPassword(password);
                            setRefused(undefined);
                        }}
                        onBack={() => setStep("probe")}
                        onSubmit={doBootstrap}
                        onRestore={() => setStep("restore")}
                    />
                )}

                {step === "restore" && (
                    <RestoreBackup url={url} secret={secret} onBack={() => setStep("bootstrap")} onSignIn={() => setStep("login")} />
                )}
            </Card>

            <div
                style={{
                    marginTop: space[4],
                    textAlign: "center",
                    color: palette.textMuted,
                    fontSize: font.size.xs,
                }}
            >
                <Button type="button" variant="link" size="xs" className="text-text-muted" onClick={() => navigate("/login", { state })}>
                    {t("onboarding:classicLogin")}
                </Button>
            </div>
        </CenteredPage>
    );
}
