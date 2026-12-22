import { Trans, useTranslation } from "react-i18next";

import { space } from "../../layout/theme";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

import { ConfirmedBanner,  StepHeading } from "./common";
import Field from "@/components/Field";
import CopyBlock from "@/components/CopyBlock";

// The server image is distroless (no shell, no cat), so `docker compose
// exec ... cat` cannot read the secret; `docker compose cp` to stdout
// can. Same command as README and docs/deploy-compose.md.
const BOOTSTRAP_SECRET_COMMAND =
    "docker compose cp platypus-server:/app/data/bootstrap.secret - | tar -xO";

interface Props {
    url: string;
    secret: string;
    username: string;
    password: string;
    busy: boolean;
    /** The last attempt was refused for its server secret. */
    wrongSecret: boolean;
    onSecret: (v: string) => void;
    onUsername: (v: string) => void;
    onPassword: (v: string) => void;
    onBack: () => void;
    onSubmit: () => void;
}

export default function BootstrapStep({
    url,
    secret,
    username,
    password,
    busy,
    wrongSecret,
    onSecret,
    onUsername,
    onPassword,
    onBack,
    onSubmit,
}: Props) {
    const { t } = useTranslation("onboarding");
    const { t: tc } = useTranslation("common");
    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[4] }}>
            <ConfirmedBanner url={url} hint={t("bootstrap.title")} />
            <StepHeading title={t("bootstrap.title")} subtitle={t("bootstrap.subtitle")} />
            <Field
                label={t("bootstrap.secretLabel")}
                error={wrongSecret && tc("errors.wrongBootstrapSecret")}
                hint={
                    <div className="grid gap-2">
                        <span>
                            <Trans
                                ns="onboarding"
                                i18nKey="bootstrap.secretHint"
                                components={{ code: <code /> }}
                            />
                        </span>
                        <CopyBlock text={BOOTSTRAP_SECRET_COMMAND} />
                    </div>
                }
            >
                <Input
                    autoFocus
                    type="password"
                    value={secret}
                    onChange={(e) => onSecret(e.target.value)}
                    data-testid="onboarding-secret"
                    aria-invalid={wrongSecret}
                />
            </Field>
            <Field label={t("bootstrap.adminUsername")}>
                <Input
                    value={username}
                    onChange={(e) => onUsername(e.target.value)}
                />
            </Field>
            <Field label={t("bootstrap.adminPassword")}>
                <Input
                    type="password"
                    value={password}
                    onChange={(e) => onPassword(e.target.value)}
                />
            </Field>
            <div style={{ display: "flex", gap: space[2] }}>
                <Button variant="outline" onClick={onBack}>
                    {tc("actions.back")}
                </Button>
                <Button
                    onClick={onSubmit}
                    disabled={!secret || !username || !password} loading={busy}
                    style={{ marginLeft: "auto" }}
                >
                    {t("bootstrap.submit")}
                </Button>
            </div>
        </div>
    );
}
