import { useCallback, useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Navigate, useLocation, useNavigate } from "react-router-dom";
import { toast } from "sonner";

import Card from "@/components/Card";
import CenteredPage from "@/components/CenteredPage";
import CheckboxLabel from "@/components/CheckboxLabel";
import { ChoiceGroup } from "@/components/ChoiceCard";
import ConfirmIdentity from "@/components/ConfirmIdentity";
import InlineError from "@/components/InlineError";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { returnTo } from "@/layout/Redirect";
import { updateSetting } from "@/lib/api";
import { listPasskeys } from "@/lib/api/passkeys";
import { forgetTypedPassword, getSession } from "@/lib/auth";
import { showAdminCreatedToast } from "@/lib/bootstrapToast";
import { humanizeError } from "@/lib/humanizeError";
import { usePageTitle } from "@/lib/pageTitle";
import { signInWithPasskey } from "@/lib/passkeySignIn";
import { passkeysWorkHere } from "@/lib/passkeysHere";
import { qk } from "@/lib/queryKeys";
import { AddDialog } from "@/pages/account/signIn/PasskeyCard";
import RecoveryCodesDialog from "@/pages/account/signIn/RecoveryCodesDialog";
import SecondFactorSetup from "@/pages/account/signIn/SecondFactorSetup";
import { useT } from "@/i18n";

import { isFirstAdmin } from "./protect";
import ShareUsage from "./ShareUsage";

type Way = "passkey" | "app";

// At the top, where a message covers no button of the next step on a phone.
const top = { position: "top-center" } as const;

// ProtectAccount is the step after the first administrator was created: a
// passkey or an app for the account, and to require one of everybody. All of it
// can be left for later. Nothing is required of anybody before the user's own
// one has worked, so nobody is locked out. After it, whether left or done,
// comes ShareUsage.
export default function ProtectAccount() {
    const { state } = useLocation();
    const navigate = useNavigate();
    const [over, setOver] = useState(false);
    const next = returnTo(state);
    // That the administrator was created is said after the last step: the message
    // stays until it is closed, and on a phone it covers the buttons of the steps.
    const leave = useCallback(() => {
        showAdminCreatedToast();
        void navigate(next, { replace: true });
    }, [navigate, next]);
    if (!isFirstAdmin(state)) return <Navigate to="/" replace />;
    return over ? <ShareUsage onDone={leave} /> : <Protect leave={() => setOver(true)} />;
}

function Protect({ leave }: { leave: () => void }) {
    const t = useT();
    const heading = usePageTitle();
    const [session] = useState(getSession);
    const [everybody, setEverybody] = useState(true);
    const [doing, setDoing] = useState<Way | "try">();
    const [codes, setCodes] = useState<string[]>();
    useEffect(() => forgetTypedPassword, []);

    async function finish() {
        if (everybody) {
            try {
                await updateSetting("auth.require_second_factor", "everybody");
                toast.success(t("onboarding:protect.required"), top);
            } catch (e) {
                toast.error(t("onboarding:protect.notRequired", { error: humanizeError(e) }), top);
            }
        }
        leave();
    }

    return (
        <CenteredPage wide={doing === "app"}>
            <ConfirmIdentity />
            <h1 ref={heading} className="text-xl font-semibold">
                {t(doing === "try" ? "onboarding:protect.try" : "onboarding:protect.title")}
            </h1>
            <p className="mt-2 mb-6 text-text-secondary">{t(doing === "try" ? "onboarding:protect.tryWhy" : "onboarding:protect.why")}</p>
            <Card>
                {codes ? (
                    <RecoveryCodesDialog codes={codes} onSaved={() => void finish()} />
                ) : doing === "app" ? (
                    <SecondFactorSetup
                        typedPassword={session?.typedPassword}
                        onDone={setCodes}
                        otherAction={
                            <Button type="button" variant="outline" onClick={() => setDoing(undefined)}>
                                {t("common:actions.back")}
                            </Button>
                        }
                    />
                ) : doing === "try" ? (
                    <TryPasskey server={session?.serverURL ?? ""} onDone={finish} onLater={leave} />
                ) : (
                    <Choose everybody={everybody} onEverybody={setEverybody} onNext={setDoing} onLater={leave} />
                )}
            </Card>
            {doing === "passkey" && (
                <AddDialog
                    typedPassword={session?.typedPassword}
                    onClose={() => setDoing(undefined)}
                    onDone={async (message) => {
                        toast.success(message, top);
                        // The server lets only somebody who signed in with a passkey require it.
                        if (everybody) setDoing("try");
                        else leave();
                    }}
                />
            )}
        </CenteredPage>
    );
}

interface ChooseProps {
    everybody: boolean;
    onEverybody: (everybody: boolean) => void;
    onNext: (way: Way) => void;
    onLater: () => void;
}

function Choose({ everybody, onEverybody, onNext, onLater }: ChooseProps) {
    const t = useT();
    const here = passkeysWorkHere(getSession()?.serverURL);
    const passkeys = useQuery({ queryKey: qk.passkeys(), queryFn: listPasskeys, enabled: here, retry: false });
    const [chosen, setChosen] = useState<Way>("passkey");
    if (here && passkeys.isPending) return <StateView state="loading" />;
    // At an IP address or with a certificate that the browser does not trust they do not work.
    const offered = here && passkeys.data?.unavailable === "";
    return (
        <div className="grid gap-4">
            {offered ? (
                <ChoiceGroup
                    label={t("onboarding:protect.title")}
                    value={chosen}
                    onChange={(way) => setChosen(way as Way)}
                    choices={(["passkey", "app"] as const).map((way) => ({
                        value: way,
                        title: t(`onboarding:protect.way.${way}`),
                        children: t(`onboarding:protect.what.${way}`),
                    }))}
                />
            ) : (
                <p className="text-sm">{t("onboarding:protect.onlyApp")}</p>
            )}
            <CheckboxLabel checked={everybody} onChange={onEverybody}>
                {t("onboarding:protect.everybody")}
            </CheckboxLabel>
            <div className="flex justify-between">
                <Button type="button" variant="ghost" onClick={onLater}>
                    {t("onboarding:protect.later")}
                </Button>
                <Button type="button" onClick={() => onNext(offered ? chosen : "app")}>
                    {t("onboarding:protect.next")}
                </Button>
            </div>
        </div>
    );
}

function TryPasskey({ server, onDone, onLater }: { server: string; onDone: () => Promise<void>; onLater: () => void }) {
    const t = useT();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<unknown>();

    async function signIn() {
        setBusy(true);
        setError(undefined);
        try {
            await signInWithPasskey(server);
            await onDone();
        } catch (e) {
            setError(e);
        } finally {
            setBusy(false);
        }
    }

    return (
        <div className="grid gap-4">
            <InlineError error={error} />
            <div className="flex justify-between">
                <Button type="button" variant="ghost" onClick={onLater}>
                    {t("onboarding:protect.later")}
                </Button>
                <Button type="button" loading={busy} onClick={() => void signIn()}>
                    {t("login:passkey")}
                </Button>
            </div>
        </div>
    );
}
