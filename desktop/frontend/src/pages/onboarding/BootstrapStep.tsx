import { Loader2 } from "lucide-react";
import { Trans, useTranslation } from "react-i18next";

import CopyButton from "../../components/CopyButton";
import { font, palette, radius, space } from "../../layout/theme";
import FieldError from "@/components/FieldError";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

import { ConfirmedBanner, Field } from "./common";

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
            <div>
                <h2 style={{ margin: 0, fontSize: font.size.lg, fontWeight: 600 }}>
                    {t("bootstrap.title")}
                </h2>
                <p
                    style={{
                        margin: `${space[1]} 0 0`,
                        color: palette.textSecondary,
                        fontSize: font.size.sm,
                    }}
                >
                    {t("bootstrap.subtitle")}
                </p>
            </div>
            <Field
                label={t("bootstrap.secretLabel")}
                helper={
                    <>
                        <Trans
                            ns="onboarding"
                            i18nKey="bootstrap.secretHint"
                            components={{ code: <code /> }}
                        />
                        <div
                            style={{
                                display: "flex",
                                alignItems: "center",
                                gap: space[2],
                                marginTop: space[2],
                            }}
                        >
                            <code
                                style={{
                                    flex: 1,
                                    minWidth: 0,
                                    overflow: "auto",
                                    whiteSpace: "nowrap",
                                    background: palette.surface,
                                    border: `1px solid ${palette.border}`,
                                    borderRadius: radius.sm,
                                    padding: `4px ${space[2]}`,
                                    fontSize: font.size.xs,
                                }}
                            >
                                {BOOTSTRAP_SECRET_COMMAND}
                            </code>
                            <CopyButton
                                text={BOOTSTRAP_SECRET_COMMAND}
                                label=""
                                successMessage="Command copied"
                            />
                        </div>
                    </>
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
                <FieldError show={wrongSecret} message={tc("errors.wrongBootstrapSecret")} />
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
                    disabled={busy || !secret || !username || !password}
                    style={{ marginLeft: "auto" }}
                >
                    {busy && <Loader2 className="size-3.5 animate-spin" />}
                    {t("bootstrap.submit")}
                </Button>
            </div>
        </div>
    );
}
