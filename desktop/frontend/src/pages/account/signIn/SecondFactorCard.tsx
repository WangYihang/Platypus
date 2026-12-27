import { Suspense, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { toast } from "sonner";

import Card from "@/components/Card";
import ConfirmDialog from "@/components/ConfirmDialog";
import ConfirmIdentity from "@/components/ConfirmIdentity";
import SettingRow from "@/components/SettingRow";
import StateView from "@/components/StateView";
import { lazyPart } from "@/components/lazyPart";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { type SecondFactorStatus, getSecondFactor, newRecoveryCodes, turnOffSecondFactor } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { clockTime } from "@/lib/time";
import { useT, withTexts } from "@/i18n";

import RecoveryCodesDialog from "./RecoveryCodesDialog";

// With the code that draws QR codes, which nothing else needs.
const SecondFactorSetup = lazyPart(withTexts(() => import("./SecondFactorSetup"), "account"));

type Doing = "setup" | "codes" | "off";

// SecondFactorCard is the user's own second factor: set it up, move it to
// another phone, new recovery codes, turn it off.
export default function SecondFactorCard() {
    const t = useT();
    const queryClient = useQueryClient();
    const status = useQuery({ queryKey: qk.secondFactor(), queryFn: getSecondFactor });
    const [doing, setDoing] = useState<Doing>();
    const [codes, setCodes] = useState<string[]>();

    async function done(made?: string[]) {
        setDoing(undefined);
        setCodes(made);
        await queryClient.invalidateQueries({ queryKey: qk.secondFactor() });
    }
    const stop = () => setDoing(undefined);

    const s = status.data;
    return (
        <Card
            header={
                <span className="flex items-center gap-2">
                    {t("account:secondFactor.title")}
                    {s?.enabled && <Badge tone="success">{t("common:secondFactor.on")}</Badge>}
                </span>
            }
        >
            {!s ? (
                <StateView state="loading" error={status.error} onRetry={() => status.refetch()} />
            ) : doing === "setup" ? (
                <Suspense fallback={<StateView state="loading" />}>
                    <SecondFactorSetup
                        change={s.enabled}
                        onDone={(made) => void done(made)}
                        otherAction={
                            <Button type="button" variant="outline" onClick={stop}>
                                {t("common:actions.cancel")}
                            </Button>
                        }
                    />
                </Suspense>
            ) : s.enabled ? (
                <TurnedOn status={s} onDo={setDoing} />
            ) : (
                <div className="grid justify-items-start gap-4">
                    <p className="text-sm text-text-secondary">{t("account:secondFactor.what")}</p>
                    <Button onClick={() => setDoing("setup")}>{t("account:secondFactor.setUp")}</Button>
                </div>
            )}
            <ConfirmDialog
                open={doing === "codes"}
                onOpenChange={stop}
                title={t("account:secondFactor.newCodes.title")}
                description={t("account:secondFactor.newCodes.description")}
                confirmLabel={t("account:secondFactor.newCodes.do")}
                destructive
                onConfirm={async () => done(await newRecoveryCodes())}
                stays
            />
            <ConfirmDialog
                open={doing === "off"}
                onOpenChange={stop}
                title={t("account:secondFactor.off.title")}
                description={t("account:secondFactor.off.description")}
                confirmLabel={t("account:secondFactor.off.do")}
                destructive
                onConfirm={async () => {
                    await turnOffSecondFactor();
                    toast.success(t("account:secondFactor.off.done"));
                    await done();
                }}
                stays
            />
            <ConfirmIdentity />
            {codes && <RecoveryCodesDialog codes={codes} onSaved={() => setCodes(undefined)} />}
        </Card>
    );
}

function TurnedOn({ status, onDo }: { status: SecondFactorStatus; onDo: (what: Doing) => void }) {
    const t = useT();
    const since = clockTime(status.created_at) ?? "";
    return (
        <>
            <SettingRow
                label={t("account:secondFactor.phone.title")}
                description={t("account:secondFactor.phone.note", { since })}
            >
                <Button size="sm" variant="outline" onClick={() => onDo("setup")}>
                    {t("account:secondFactor.phone.change")}
                </Button>
            </SettingRow>
            <SettingRow
                label={t("account:secondFactor.codes.name")}
                description={t("account:secondFactor.codes.left", { count: status.recovery_codes_left })}
            >
                <Button size="sm" variant="outline" onClick={() => onDo("codes")}>
                    {t("account:secondFactor.newCodes.do")}
                </Button>
            </SettingRow>
            <SettingRow label={t("account:tokens.title")} description={t("account:secondFactor.tokens.note")}>
                <Button asChild size="sm" variant="outline">
                    <Link to="/account/tokens">{t("account:secondFactor.tokens.show")}</Link>
                </Button>
            </SettingRow>
            <SettingRow
                borderless
                label={t("account:secondFactor.off.name")}
                description={t(status.required ? "account:secondFactor.off.required" : "account:secondFactor.off.note")}
            >
                <Button size="sm" variant="outline" disabled={status.required} onClick={() => onDo("off")}>
                    {t("account:secondFactor.off.do")}
                </Button>
            </SettingRow>
        </>
    );
}
