import { type FormEvent, useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link, useLocation, useNavigate } from "react-router-dom";

import Card from "@/components/Card";
import CenteredPage from "@/components/CenteredPage";
import { SignInCodeField, useSignInCode } from "@/components/CodeField";
import DataList from "@/components/DataList";
import Field from "@/components/Field";
import InlineError from "@/components/InlineError";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { type LinkPurpose, lookAtLink, redeemLink } from "@/lib/api";
import { statusOf } from "@/lib/apiError";
import { login } from "@/lib/auth";
import { NAME_MAX } from "@/lib/names";
import { longEnough, passwordRefused, useShortestPassword } from "@/lib/newPassword";
import { usePageTitle } from "@/lib/pageTitle";
import { qk } from "@/lib/queryKeys";
import { defaultServerURL, hostnameFromURL } from "@/lib/servers";
import { clockTime } from "@/lib/time";
import { roleUntil } from "@/lib/useRoles";
import { translated, useT } from "@/i18n";

// AccountLink is what somebody sees who opens a link from an administrator:
// they choose a name and a password, or only a password, and are signed in.
export default function AccountLink() {
    const { hash } = useLocation();
    const navigate = useNavigate();
    const [secret, setSecret] = useState(hash.slice(1));
    // A second link in the same tab only changes the hash.
    if (hash && hash.slice(1) !== secret) setSecret(hash.slice(1));
    // The secret goes out of the address bar, and so out of the history.
    useEffect(() => {
        if (hash) void navigate("/link", { replace: true });
    }, [hash, navigate]);
    const { data, error } = useQuery({
        queryKey: qk.linkPurpose(secret),
        queryFn: () => lookAtLink(secret),
        enabled: secret !== "",
        retry: false,
        // Using the link up must not turn this page into "does not work".
        staleTime: Infinity,
        gcTime: 0,
    });
    if (secret && !data && !error) return <StateView state="loading" />;
    return (
        <CenteredPage>
            <Card className="[&>div]:p-6">
                {data ? <Accept key={secret} purpose={data} secret={secret} /> : <Refused error={error} />}
            </Card>
        </CenteredPage>
    );
}

function Refused({ error }: { error: unknown }) {
    const t = useT();
    const heading = usePageTitle();
    const dead = !error || statusOf(error) === 404 || statusOf(error) === 400;
    return (
        <div className="grid gap-3">
            <h1 ref={heading} className="text-xl font-semibold">{t("login:link.dead")}</h1>
            {dead ? <p className="text-sm text-text-secondary">{t("login:link.deadWhy")}</p> : <InlineError error={error} />}
            <Link to="/login" className="text-sm underline">{t("login:link.toLogin")}</Link>
        </div>
    );
}

interface Chosen {
    username: string;
    password: string;
    again: string;
}

const complete = ({ username, password, again }: Chosen, shortest: number) => username.trim() !== "" && longEnough(password, shortest) && again !== "";

function Accept({ purpose, secret }: { purpose: LinkPurpose; secret: string }) {
    const t = useT();
    const heading = usePageTitle();
    const navigate = useNavigate();
    const code = useSignInCode();
    const shortest = useShortestPassword(defaultServerURL());
    const [chosen, setChosen] = useState<Chosen>({ username: purpose.username ?? "", password: "", again: "" });
    const [taken, setTaken] = useState(false);
    const [refused, setRefused] = useState<string>();
    // A password was left, or the form was sent: say if the two differ, which
    // they do anyway while one is being typed.
    const [compare, setCompare] = useState(false);
    // Whom to sign in, once the link was used.
    const [done, setDone] = useState<string>();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<unknown>(null);
    const invited = purpose.kind === "invitation";

    function change(next: Partial<Chosen>) {
        setChosen({ ...chosen, ...next });
        setTaken(false);
        setRefused(undefined);
        setCompare(false);
    }

    async function submit(e: FormEvent) {
        e.preventDefault();
        if (chosen.again !== chosen.password) {
            setCompare(true);
            return;
        }
        setBusy(true);
        setError(null);
        try {
            const name = done ?? (await redeemLink(purpose, secret, chosen.username.trim(), chosen.password));
            setDone(name);
            await login(defaultServerURL(), name, chosen.password, code.given);
            void navigate("/projects", { replace: true });
        } catch (err) {
            if (code.refused(err)) return;
            if (!done && statusOf(err) === 409) setTaken(true);
            else if (passwordRefused(err)) setRefused(passwordRefused(err));
            else setError(err);
        } finally {
            setBusy(false);
        }
    }

    const ready = done ? code.ready : complete(chosen, shortest);
    return (
        <form onSubmit={(e) => void submit(e)} className="grid gap-4">
            <div className="grid gap-1">
                <h1 ref={heading} className="text-xl font-semibold">
                    {code.needed ? t("common:secondFactor.enter") : t(invited ? "login:link.join" : "login:link.newPassword")}
                </h1>
                <p className="text-sm text-text-secondary">{hostnameFromURL(defaultServerURL())}</p>
            </div>
            {done ? (
                <p role="status" className="text-sm text-text-secondary">{t(invited ? "login:link.joined" : "login:link.changed")}</p>
            ) : (
                <Choose purpose={purpose} chosen={chosen} onChange={change} taken={taken} refused={refused} shortest={shortest} compare={compare} onLeave={() => setCompare(true)} />
            )}
            {code.needed && <SignInCodeField step={code} />}
            <InlineError error={error} />
            <Button type="submit" className="w-full" loading={busy} disabled={!ready}>
                {t(done ? "common:actions.logIn" : invited ? "login:link.create" : "login:link.save")}
            </Button>
        </form>
    );
}

interface ChooseProps {
    purpose: LinkPurpose;
    chosen: Chosen;
    onChange: (next: Partial<Chosen>) => void;
    /** Somebody has the name already. */
    taken: boolean;
    /** Why the server does not take the password. */
    refused?: string;
    shortest: number;
    /** Say it if the two passwords differ. */
    compare: boolean;
    onLeave: () => void;
}

function Choose({ purpose, chosen, onChange, taken, refused, shortest, compare, onLeave }: ChooseProps) {
    const t = useT();
    const invited = purpose.kind === "invitation";
    const wrongAgain = compare && chosen.again !== "" && chosen.again !== chosen.password;
    return (
        <>
            <DataList items={facts(t, purpose)} />
            {invited && (
                <Field label={t("common:labels.username")} hint={t("login:link.usernameHint")} error={taken && t("login:link.taken")}>
                    <Input
                        autoFocus
                        autoComplete="username"
                        maxLength={NAME_MAX}
                        value={chosen.username}
                        aria-invalid={taken}
                        onChange={(e) => onChange({ username: e.target.value })}
                    />
                </Field>
            )}
            <Field label={t(invited ? "common:labels.password" : "login:link.password")} hint={t("common:password.hint", { count: shortest })} error={refused}>
                <Input type="password" autoComplete="new-password" autoFocus={!invited} value={chosen.password} aria-invalid={!!refused} onBlur={onLeave} onChange={(e) => onChange({ password: e.target.value })} />
            </Field>
            <Field label={t("login:link.again")} error={wrongAgain && t("login:link.notSame")}>
                <Input type="password" autoComplete="new-password" value={chosen.again} aria-invalid={wrongAgain} onBlur={onLeave} onChange={(e) => onChange({ again: e.target.value })} />
            </Field>
            {!invited && <p className="text-sm text-text-secondary">{t("login:link.ends")}</p>}
        </>
    );
}

function facts(t: ReturnType<typeof useT>, p: LinkPurpose) {
    const until = { label: t("login:link.until"), value: clockTime(p.expires_at) };
    if (p.kind === "password") return [{ label: t("common:labels.user"), value: p.username }, until];
    return [
        { label: t("login:link.by"), value: p.made_by },
        {
            label: t("login:link.gives"),
            value: p.projects.length ? (
                <ul>
                    {p.projects.map((r) => (
                        <li key={r.id}>{roleUntil({ project: r.name, role: translated("common:roles", r.role, r.role), endsAt: r.ends_at, hosts: r })}</li>
                    ))}
                </ul>
            ) : (
                t("login:link.noProject")
            ),
        },
        until,
    ];
}
