import { useLocation } from "react-router-dom";

import { edition } from "@edition/index";
import { useT } from "@/i18n";

import { returnTo } from "../../layout/Redirect";
import { space } from "../../layout/theme";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

import { ConfirmedBanner,  StepHeading } from "./common";
import { type SignInCode, SignInCodeField } from "@/components/CodeField";
import Field from "@/components/Field";

interface Props {
    url: string;
    username: string;
    password: string;
    busy: boolean;
    /** The last attempt was refused for its username or password. */
    wrongLogin: boolean;
    code: SignInCode;
    onUsername: (v: string) => void;
    onPassword: (v: string) => void;
    onBack: () => void;
    onSubmit: () => void;
}

export default function LoginStep({
    url,
    username,
    password,
    busy,
    wrongLogin,
    code,
    onUsername,
    onPassword,
    onBack,
    onSubmit,
}: Props) {
    const t = useT();
    const { state } = useLocation();
    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[4] }}>
            <ConfirmedBanner url={url} hint={t("onboarding:login.title")} />
            <StepHeading title={t("onboarding:login.title")} subtitle={t("onboarding:login.subtitle")} />
            {code.needed ? (
                <SignInCodeField step={code} />
            ) : (
                <>
                    <Field label={t("common:labels.username")}>
                        <Input
                            autoFocus
                            value={username}
                            onChange={(e) => onUsername(e.target.value)}
                            data-testid="onboarding-username"
                        />
                    </Field>
                    <Field label={t("common:labels.password")} error={wrongLogin && t("common:errors.wrongCredentials")}>
                        <Input
                            type="password"
                            value={password}
                            onChange={(e) => onPassword(e.target.value)}
                            data-testid="onboarding-password"
                            aria-invalid={wrongLogin}
                        />
                    </Field>
                </>
            )}
            <div style={{ display: "flex", gap: space[2] }}>
                <Button variant="outline" onClick={code.needed ? code.reset : onBack}>
                    {t("common:actions.back")}
                </Button>
                <Button
                    onClick={onSubmit}
                    disabled={!username || !password || !code.ready} loading={busy}
                    style={{ marginLeft: "auto" }}
                    data-testid="onboarding-login"
                >
                    {t("common:actions.logIn")}
                </Button>
            </div>
            {!code.needed && edition.SignIn && <edition.SignIn server={url} from={returnTo(state)} />}
        </div>
    );
}
