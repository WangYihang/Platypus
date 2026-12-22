import { useTranslation } from "react-i18next";

import { space } from "../../layout/theme";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

import { ConfirmedBanner,  StepHeading } from "./common";
import Field from "@/components/Field";

interface Props {
    url: string;
    username: string;
    password: string;
    busy: boolean;
    /** The last attempt was refused for its username or password. */
    wrongLogin: boolean;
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
    onUsername,
    onPassword,
    onBack,
    onSubmit,
}: Props) {
    const { t } = useTranslation("onboarding");
    const { t: tc } = useTranslation("common");
    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[4] }}>
            <ConfirmedBanner url={url} hint={t("login.title")} />
            <StepHeading title={t("login.title")} subtitle={t("login.subtitle")} />
            <Field label={tc("labels.username")}>
                <Input
                    autoFocus
                    value={username}
                    onChange={(e) => onUsername(e.target.value)}
                    data-testid="onboarding-username"
                />
            </Field>
            <Field label={tc("labels.password")} error={wrongLogin && tc("errors.wrongCredentials")}>
                <Input
                    type="password"
                    value={password}
                    onChange={(e) => onPassword(e.target.value)}
                    data-testid="onboarding-password"
                    aria-invalid={wrongLogin}
                />
            </Field>
            <div style={{ display: "flex", gap: space[2] }}>
                <Button variant="outline" onClick={onBack}>
                    {tc("actions.back")}
                </Button>
                <Button
                    onClick={onSubmit}
                    disabled={!username || !password} loading={busy}
                    style={{ marginLeft: "auto" }}
                    data-testid="onboarding-login"
                >
                    {tc("actions.logIn")}
                </Button>
            </div>
        </div>
    );
}
