import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";

import { space } from "../../layout/theme";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { NAME_MAX } from "@/lib/names";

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
    /** Why the password is not taken. */
    refused?: string;
    shortest: number;
    onSecret: (v: string) => void;
    onUsername: (v: string) => void;
    onPassword: (v: string) => void;
    onBack: () => void;
    onSubmit: () => void;
    onRestore: () => void;
}

export default function BootstrapStep({
    url,
    secret,
    username,
    password,
    busy,
    wrongSecret,
    refused,
    shortest,
    onSecret,
    onUsername,
    onPassword,
    onBack,
    onSubmit,
    onRestore,
}: Props) {
    const t = useT();
    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[4] }}>
            <ConfirmedBanner url={url} hint={t("onboarding:bootstrap.title")} />
            <StepHeading title={t("onboarding:bootstrap.title")} subtitle={t("onboarding:bootstrap.subtitle")} />
            <Field
                label={t("onboarding:bootstrap.secretLabel")}
                error={wrongSecret && t("common:errors.wrongBootstrapSecret")}
                hint={
                    <div className="grid gap-2">
                        <span>
                            <Trans
                                k="onboarding:bootstrap.secretHint"
                                parts={{ code: <code /> }}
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
            <Field label={t("onboarding:bootstrap.adminUsername")}>
                <Input
                    value={username}
                    maxLength={NAME_MAX}
                    onChange={(e) => onUsername(e.target.value)}
                />
            </Field>
            <Field label={t("onboarding:bootstrap.adminPassword")} hint={t("common:password.hint", { count: shortest })} error={refused}>
                <Input
                    type="password"
                    aria-invalid={!!refused}
                    value={password}
                    onChange={(e) => onPassword(e.target.value)}
                />
            </Field>
            <div style={{ display: "flex", gap: space[2] }}>
                <Button variant="outline" onClick={onBack}>
                    {t("common:actions.back")}
                </Button>
                <Button
                    onClick={onSubmit}
                    disabled={!secret || !username || !password} loading={busy}
                    style={{ marginLeft: "auto" }}
                >
                    {t("onboarding:bootstrap.submit")}
                </Button>
            </div>
            <Button variant="link" size="sm" onClick={onRestore}>
                {t("onboarding:restore.link")}
            </Button>
        </div>
    );
}
