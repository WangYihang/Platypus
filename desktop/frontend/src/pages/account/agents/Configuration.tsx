import { useEffect, useRef, useState } from "react";
import { Download } from "lucide-react";
import { Link } from "react-router-dom";

import CopyBlock from "@/components/CopyBlock";
import Disclosure from "@/components/Disclosure";
import Mono from "@/components/Mono";
import Section from "@/components/Section";
import ViewTabs from "@/components/ViewTabs";
import { Button } from "@/components/ui/button";
import type { IssueAccountPATResponse, MCPInfo } from "@/lib/api";
import { spaced } from "@/lib/nouns";

import { AGENTS_PATH } from "./access";
import { type AIClient, CA_FILE, type Shell, trustCommand } from "./clients";
import ConnectionStatus from "./ConnectionStatus";
import { locale, useT } from "@/i18n";
import Trans from "@/i18n/Trans";

const SHELLS = [
    { value: "posix", label: "macOS / Linux" },
    { value: "fish", label: "fish" },
    { value: "powershell", label: "Windows" },
] as const;

interface Props {
    client: AIClient;
    server: string;
    issued: IssueAccountPATResponse;
    info: MCPInfo;
}

// Configuration is what to copy into the client, and whether it worked.
export default function Configuration({ client, server, issued, info }: Props) {
    const t = useT();
    const [shell, setShell] = useState<Shell>(() => (/win/i.test(navigator.platform) ? "powershell" : "posix"));
    const top = useRef<HTMLDivElement>(null);
    // The button that led here is far down the page.
    useEffect(() => {
        // Braces: browsers may return a promise here, which is no clean-up.
        top.current?.scrollIntoView?.();
    }, []);
    const ownCertificate = !!info.ca_pem;
    const stepsFor = (shell: Shell) =>
        client.steps({ url: `${server}/api/v1/mcp`, token: issued.token, shell, ownCertificate });
    const steps = stepsFor(shell);
    const perShell =
        (ownCertificate && client.caVariable) ||
        JSON.stringify(stepsFor("posix")) !== JSON.stringify(stepsFor("powershell"));
    return (
        <div ref={top} className="grid gap-8">
            {/* Stays in view while the steps scroll under it. */}
            <div className="sticky -top-1 z-10 bg-background pt-1">
                <ConnectionStatus tokenID={issued.token_id} />
            </div>
            <Section title={t("account:agents.setup.token")}>
                <div className="grid gap-3">
                    <CopyBlock text={issued.token} />
                    <p className="text-xs text-text-muted">
                        {t("account:agents.setup.tokenHint", {
                            date: new Date(issued.expires_at).toLocaleDateString(locale("en"), { dateStyle: "long" }),
                        })}
                    </p>
                </div>
            </Section>
            <Section
                title={t("account:agents.setup.title", { client: spaced(client.label) })}
                aside={perShell && <ViewTabs value={shell} onChange={setShell} options={SHELLS} />}
            >
                <ol className="grid gap-4">
                    {info.ca_pem && (
                        <li className="grid gap-2 text-sm">
                            <CertificateStep client={client} pem={info.ca_pem} shell={shell} />
                        </li>
                    )}
                    {steps.map((s, i) => (
                        <li key={i} className="grid gap-2 text-sm">
                            <span className="text-text-secondary">
                                {s.text} {s.file && <Mono>{s.file}</Mono>}
                            </span>
                            {s.code && <CopyBlock text={s.code} />}
                        </li>
                    ))}
                </ol>
                <p className="mt-3 text-xs text-text-muted">
                    <Trans
                        k="account:agents.setup.docs"
                        values={{ client: client.label }}
                        // oxlint-disable-next-line jsx-a11y/anchor-has-content
                        parts={{ docs: <a href={client.docs} target="_blank" rel="noopener noreferrer" /> }}
                    />
                </p>
            </Section>
            <div className="grid gap-3">
                <Disclosure summary={t("account:agents.trouble.title")}>
                    <p>
                        <Trans k="account:agents.trouble.certificate" parts={{ strong: <strong /> }} />
                    </p>
                    <p>
                        <Trans k="account:agents.trouble.token" parts={{ strong: <strong /> }} />
                    </p>
                    <p>
                        <Trans
                            k="account:agents.trouble.unreachable"
                            values={{ server }}
                            parts={{ strong: <strong />, mono: <Mono /> }}
                        />
                    </p>
                </Disclosure>
                <div>
                    <Button asChild variant="outline" size="sm">
                        <Link to={AGENTS_PATH}>{t("account:agents.setup.done")}</Link>
                    </Button>
                </div>
            </div>
        </div>
    );
}

function CertificateStep({ client, pem, shell }: { client: AIClient; pem: string; shell: Shell }) {
    const t = useT();
    const variable = client.caVariable;
    const how = !variable ? "docs" : variable.startsWith("NODE_") ? "node" : "run";
    return (
        <>
            <span className="text-text-secondary">
                {t(`account:agents.certificate.${how}`)}
            </span>
            <Button asChild size="sm" variant="outline" className="w-fit">
                <a href={`data:application/x-pem-file,${encodeURIComponent(pem)}`} download={CA_FILE}>
                    <Download />
                    {CA_FILE}
                </a>
            </Button>
            {variable && <CopyBlock text={trustCommand(variable, shell)} />}
        </>
    );
}
