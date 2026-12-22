import { useState } from "react";
import { Download } from "lucide-react";
import { Link } from "react-router-dom";

import CopyBlock from "@/components/CopyBlock";
import Disclosure from "@/components/Disclosure";
import Mono from "@/components/Mono";
import Section from "@/components/Section";
import ViewTabs from "@/components/ViewTabs";
import { Button } from "@/components/ui/button";
import type { IssueAccountPATResponse, MCPInfo } from "@/lib/api";

import { AGENTS_PATH } from "./access";
import type { AIClient, OS } from "./clients";
import ConnectionStatus from "./ConnectionStatus";

const SYSTEMS = [
    { value: "unix", label: "macOS / Linux" },
    { value: "windows", label: "Windows" },
] as const;

interface Props {
    client: AIClient;
    server: string;
    issued: IssueAccountPATResponse;
    info: MCPInfo;
}

// Configuration is what to copy into the client, and whether it worked.
export default function Configuration({ client, server, issued, info }: Props) {
    const [os, setOS] = useState<OS>(() => (/win/i.test(navigator.platform) ? "windows" : "unix"));
    const steps = client.steps({ url: `${server}/api/v1/mcp`, token: issued.token, os });
    const perSystem = client.steps({ url: "", token: "", os: "unix" })[0].code !== client.steps({ url: "", token: "", os: "windows" })[0].code;
    return (
        <>
            <Section title="The token">
                <div className="grid gap-3">
                    <CopyBlock text={issued.token} />
                    <p className="text-xs text-text-muted">
                        Shown only now. It works until {new Date(issued.expires_at).toLocaleDateString("en", { dateStyle: "long" })}. If you lose it, revoke this
                        agent and connect it again.
                    </p>
                </div>
            </Section>
            <Section
                title={`Set up ${client.label}`}
                aside={perSystem && <ViewTabs value={os} onChange={setOS} options={SYSTEMS} />}
            >
                <ol className="grid gap-4">
                    {info.ca_pem && (
                        <li className="grid gap-2 text-sm">
                            <CertificateStep client={client} pem={info.ca_pem} os={os} />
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
                    Something looks different?{" "}
                    <a href={client.docs} target="_blank" rel="noopener noreferrer">
                        {client.label} documentation
                    </a>
                </p>
            </Section>
            <Section title="Connection">
                <div className="grid gap-3">
                    <ConnectionStatus tokenID={issued.token_id} />
                    <Disclosure summary="It does not connect">
                        <p>
                            <strong>Certificate not trusted</strong> (unable to verify, self-signed, unknown issuer): the
                            client has to trust this server's certificate. Do not turn the check off: the token would go
                            to whoever answers.
                        </p>
                        <p>
                            <strong>401 or invalid token</strong>: the token was cut off when pasting, has expired or was
                            revoked.
                        </p>
                        <p>
                            <strong>No answer, or 404</strong>: from the client's computer, open <Mono>{server}</Mono> in
                            a browser. If that fails, the address or a firewall is the reason.
                        </p>
                    </Disclosure>
                    <div>
                        <Button asChild variant="outline" size="sm">
                            <Link to={AGENTS_PATH}>Done</Link>
                        </Button>
                    </div>
                </div>
            </Section>
        </>
    );
}

function CertificateStep({ client, pem, os }: { client: AIClient; pem: string; os: OS }) {
    const variable = client.caVariable;
    return (
        <>
            <span className="text-text-secondary">
                Clients do not trust this server's certificate by themselves. Best is a trusted one, which whoever runs
                the server can install. Until then,{" "}
                {variable
                    ? "download it to your home folder and run this, so that this client trusts it."
                    : "download it and add it as the client's documentation says."}
            </span>
            <Button asChild size="sm" variant="outline" className="w-fit">
                <a href={`data:application/x-pem-file,${encodeURIComponent(pem)}`} download={CA_FILE}>
                    <Download />
                    {CA_FILE}
                </a>
            </Button>
            {variable && <CopyBlock text={trustCommand(variable, os)} />}
        </>
    );
}

const CA_FILE = "platypus-ca.pem";

function trustCommand(variable: string, os: OS): string {
    if (os === "windows") {
        const file = `"$HOME\\${CA_FILE}"`;
        return `$env:${variable} = ${file}; [Environment]::SetEnvironmentVariable('${variable}', ${file}, 'User')`;
    }
    const line = `export ${variable}="$HOME/${CA_FILE}"`;
    return `${line}; echo '${line}' >> ~/.\${SHELL##*/}rc`;
}
