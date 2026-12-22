import { useTranslation } from "react-i18next";

import { space } from "../../layout/theme";
import { hostnameFromURL } from "../../lib/servers";
import { PublicServerInfo } from "../../lib/auth";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

import {  StepHeading } from "./common";
import Field from "@/components/Field";
import InlineError from "@/components/InlineError";

interface Props {
    url: string;
    name: string;
    probing: boolean;
    probeError: string | null;
    probeInfo: PublicServerInfo | null;
    // True when the last probe attempt failed against this exact URL.
    blocked: boolean;
    onURL: (v: string) => void;
    onName: (v: string) => void;
    onBack: () => void;
    onNext: () => void;
}

export default function ProbeStep({
    url,
    name,
    probing,
    probeError,
    blocked,
    onURL,
    onName,
    onBack,
    onNext,
}: Props) {
    const { t } = useTranslation("onboarding");
    const { t: tc } = useTranslation("common");
    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[4] }}>
            <StepHeading title={t("probe.title")} subtitle={t("probe.subtitle")} />
            <Field label={tc("labels.serverUrl")}>
                <Input
                    value={url}
                    onChange={(e) => onURL(e.target.value)}
                    placeholder="https://localhost:9443"
                    autoFocus
                    data-testid="onboarding-url"
                />
            </Field>
            <Field label={tc("labels.displayName")}>
                <Input
                    value={name}
                    onChange={(e) => onName(e.target.value)}
                    placeholder={hostnameFromURL(url)}
                    data-testid="onboarding-name"
                />
            </Field>
            {probeError && (
                <div data-testid="onboarding-probe-error">
                    <InlineError error={probeError} />
                </div>
            )}
            <div style={{ display: "flex", gap: space[2] }}>
                <Button variant="outline" onClick={onBack}>
                    {tc("actions.back")}
                </Button>
                <Button
                    onClick={onNext}
                    disabled={!url || blocked} loading={probing}
                    style={{ marginLeft: "auto" }}
                    data-testid="onboarding-probe"
                >
                    {tc("actions.continue")}
                </Button>
            </div>
        </div>
    );
}
