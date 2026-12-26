import { type FormEvent, type ReactNode, useState } from "react";
import { useQuery } from "@tanstack/react-query";

import CodeField from "@/components/CodeField";
import Field from "@/components/Field";
import InlineError from "@/components/InlineError";
import PasswordAgain from "@/components/PasswordAgain";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { newSecondFactor, setSecondFactor } from "@/lib/api";
import { statusOf } from "@/lib/apiError";
import { codeRefused, codeRefusedText } from "@/lib/codeRefused";
import { withSignInProof } from "@/lib/proof";
import { useT } from "@/i18n";

import AddToApp from "./AddToApp";

interface Props {
    /** Another app takes a code of the old one as well as the password. */
    change?: boolean;
    /** The password, when it was typed just now to sign in. */
    typedPassword?: string;
    onDone: (recoveryCodes: string[]) => void;
    /** Cancel, or sign out where the setup is required. */
    otherAction: ReactNode;
}

type Place = "password" | "currentCode" | "code";
type Problem = { at: Place; text: string } | { at: "form"; error: unknown };

// Which field an error belongs to.
function problemOf(e: unknown, wrongPassword: string): Problem {
    if (codeRefused(e)) return { at: e.body.reason === "new_code_wrong" ? "code" : "currentCode", text: codeRefusedText(e) };
    if (statusOf(e) === 403) return { at: "password", text: wrongPassword };
    return { at: "form", error: e };
}

// SecondFactorSetup turns the second factor on, or moves it to another phone.
// The server stores nothing until the code of the new app is right.
export default function SecondFactorSetup({ change = false, typedPassword, onDone, otherAction }: Props) {
    const t = useT();
    // Kept for as long as this is open: another one would not match the app.
    const made = useQuery({ queryKey: ["newSecondFactor"], queryFn: newSecondFactor, staleTime: Infinity, gcTime: 0 });
    const [password, setPassword] = useState(typedPassword ?? "");
    const [askPassword, setAskPassword] = useState(!typedPassword);
    const [proof, setProof] = useState<string>();
    const [currentCode, setCurrentCode] = useState("");
    const [code, setCode] = useState("");
    const [busy, setBusy] = useState(false);
    const [problem, setProblem] = useState<Problem>();

    const errorAt = (at: Place) => (problem?.at === at ? problem.text : undefined);

    async function submit(e: FormEvent) {
        e.preventDefault();
        if (!made.data || busy) return;
        setBusy(true);
        setProblem(undefined);
        try {
            const secret = made.data.secret;
            const chosen = { secret, code, account_password: password, ...(change && { current_code: currentCode }) };
            onDone(await withSignInProof(proof, () => setSecondFactor(chosen)));
        } catch (err) {
            const found = problemOf(err, t("common:errors.wrongCurrentPassword"));
            setProblem(proof && found.at === "password" ? { at: "form", error: err } : found);
            if (found.at === "password") {
                setAskPassword(true);
                setProof(undefined); // it may be too old
            }
        } finally {
            setBusy(false);
        }
    }

    const complete = [password || proof, code, !change || currentCode].every(Boolean);
    if (!made.data) {
        return <StateView state="loading" error={made.error} onRetry={() => made.refetch()} />;
    }
    return (
        <form onSubmit={(e) => void submit(e)} className="grid gap-6">
            <Step n={1}>
                {askPassword ? (
                    <PasswordAgain proof={proof} onProof={setProof}>
                        <Field label={t("account:secondFactor.setup.password")} error={errorAt("password")}>
                            <Input
                                type="password"
                                autoFocus
                                autoComplete="current-password"
                                className="max-w-72"
                                value={password}
                                onChange={(e) => setPassword(e.target.value)}
                                aria-invalid={!!errorAt("password")}
                            />
                        </Field>
                    </PasswordAgain>
                ) : (
                    <>
                        <Heading>{t("account:secondFactor.setup.passwordDone")}</Heading>
                        <p className="text-sm text-text-secondary">{t("account:secondFactor.setup.passwordDoneNote")}</p>
                    </>
                )}
                {change && (
                    <CodeField
                        autoFocus={false}
                        label={t("account:secondFactor.setup.currentCode")}
                        hint={t("account:secondFactor.orRecoveryCode")}
                        value={currentCode}
                        onChange={setCurrentCode}
                        error={errorAt("currentCode")}
                    />
                )}
            </Step>
            <Step n={2}>
                <Heading>{t("account:secondFactor.setup.add")}</Heading>
                <p className="text-sm text-text-secondary">{t("account:secondFactor.setup.apps")}</p>
                <AddToApp made={made.data} />
            </Step>
            <Step n={3}>
                <CodeField
                    digits
                    autoFocus={!askPassword}
                    label={t("account:secondFactor.setup.firstCode")}
                    value={code}
                    onChange={setCode}
                    error={errorAt("code")}
                />
                <InlineError error={problem?.at === "form" && problem.error} />
                <div className="flex flex-wrap gap-2">
                    <Button type="submit" loading={busy} disabled={!complete}>
                        {t(change ? "account:secondFactor.setup.change" : "account:secondFactor.setup.turnOn")}
                    </Button>
                    {otherAction}
                </div>
                <p className="text-xs text-text-muted">
                    {t(change ? "account:secondFactor.setup.changeNote" : "account:secondFactor.setup.turnOnNote")}
                </p>
            </Step>
        </form>
    );
}

const Heading = ({ children }: { children: string }) => <h3 className="text-sm font-medium">{children}</h3>;

function Step({ n, children }: { n: number; children: ReactNode }) {
    return (
        <div className="flex gap-3">
            <span
                aria-hidden
                className="flex size-6 shrink-0 items-center justify-center rounded-full border border-border-strong text-xs"
            >
                {n}
            </span>
            <div className="grid min-w-0 flex-1 gap-3">{children}</div>
        </div>
    );
}
