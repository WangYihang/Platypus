import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { RadioGroup } from "radix-ui";
import { toast } from "sonner";

import Card from "@/components/Card";
import ConfirmDialog from "@/components/ConfirmDialog";
import RadioLine from "@/components/RadioLine";
import RelativeTime from "@/components/RelativeTime";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { type AccountPAT, endOldSecret, type IssueAccountPATResponse, newSecret } from "@/lib/api";
import { asDay } from "@/pages/access/Summary";

import EndChoice, { USUAL_DAYS } from "./EndChoice";
import { endsSoon } from "./endsSoon";

const HOUR = 3600;
/** How long the old secret works on, in seconds: a week at most. */
const LIVES = { now: 0, day: 24 * HOUR, days: 72 * HOUR, week: 168 * HOUR };
type Life = keyof typeof LIVES;

interface Props {
    id: string;
    /** The secret before the current one, when the page was opened. */
    old: AccountPAT["old_secret"];
    /** The end of the token. */
    end: string;
    /** An older token can do more than its permissions say, and keeps its end. */
    older: boolean;
    onIssued: (issued: IssueAccountPATResponse) => void;
}

// SecretCard gives a token a new secret, and ends the old one.
export default function SecretCard({ id, old: first, end, older, onIssued }: Props) {
    const t = useT();
    const queryClient = useQueryClient();
    const [old, setOld] = useState(first);
    const [asking, setAsking] = useState<"new" | "end" | null>(null);
    const [life, setLife] = useState<Life>("day");
    const [days, setDays] = useState<number | null>(null);
    const close = (open: boolean) => !open && setAsking(null);
    const changed = (now: Props["old"]) => {
        setOld(now);
        void queryClient.invalidateQueries({ queryKey: ["accountPATs"] });
    };
    const askNew = () => {
        setDays(endsSoon(end) && !older ? USUAL_DAYS : null);
        setAsking("new");
    };
    return (
        <Card header={t("account:tokens.secret.title")}>
            <div className="grid justify-items-start gap-3 text-sm">
                {old ? (
                    <>
                        <p>
                            <Trans k="account:tokens.secret.old" parts={{ time: <RelativeTime value={old.until} /> }} />{" "}
                            {old.last_used_at ? (
                                <Trans k="account:tokens.secret.used" parts={{ time: <RelativeTime value={old.last_used_at} /> }} />
                            ) : (
                                t("account:tokens.secret.unused")
                            )}
                        </p>
                        <Button size="sm" variant="outline" className="text-danger" onClick={() => setAsking("end")}>
                            {t("account:tokens.secret.end")}
                        </Button>
                    </>
                ) : (
                    <p className="text-text-secondary">{t("account:tokens.secret.note")}</p>
                )}
                <Button size="sm" variant="outline" onClick={askNew}>
                    {t("account:tokens.secret.new")}
                </Button>
            </div>

            <ConfirmDialog
                open={asking === "new"}
                onOpenChange={close}
                title={t("account:tokens.secret.newTitle")}
                description={t(old ? "account:tokens.secret.newAgain" : "account:tokens.secret.newNote")}
                confirmLabel={t("account:tokens.secret.new")}
                destructive={life === "now"}
                confirmDisabled={days === 0}
                onConfirm={async () => {
                    const issued = await newSecret(id, LIVES[life], days);
                    changed(issued.old_secret);
                    onIssued(issued);
                }}
            >
                <RadioGroup.Root
                    aria-label={t("account:tokens.secret.life")}
                    value={life}
                    onValueChange={(v) => setLife(v as Life)}
                    className="grid gap-2"
                >
                    <p className="text-sm font-medium">{t("account:tokens.secret.life")}</p>
                    {(Object.keys(LIVES) as Life[]).map((l) => (
                        <RadioLine key={l} value={l}>
                            {t(`account:tokens.secret.lives.${l}`)}
                        </RadioLine>
                    ))}
                </RadioGroup.Root>
                {older ? (
                    <p className="text-sm">{t("account:tokens.secret.olderEnd", { date: asDay(new Date(end)) })}</p>
                ) : (
                    <EndChoice end={end} days={days} onChange={setDays} />
                )}
            </ConfirmDialog>
            <ConfirmDialog
                open={asking === "end"}
                onOpenChange={close}
                title={t("account:tokens.secret.endTitle")}
                description={t("account:tokens.secret.endNote")}
                confirmLabel={t("account:tokens.secret.end")}
                destructive
                onConfirm={async () => {
                    await endOldSecret(id);
                    changed(undefined);
                    toast.success(t("account:tokens.secret.ended"));
                }}
            />
        </Card>
    );
}
