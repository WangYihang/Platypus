import { CA_FILE } from "@/lib/clientSetup";
import type { NonEmpty } from "@/lib/list";

// The AI clients the connect page writes a configuration for. Formats are
// from each client's documentation (docs), read on FORMATS_READ.
import { t, type TextKey } from "@/i18n";

export const FORMATS_READ = "2026-12-22";

// The shell the commands are for. zsh and bash share theirs.
export type Shell = "posix" | "fish" | "powershell";

export interface Connection {
    url: string;
    token: string;
    shell: Shell;
    // The client has to be told to trust the certificate.
    ownCertificate: boolean;
}

export interface Step {
    text: string;
    // A file to put the code into; without it the code is a command.
    file?: string;
    code?: string;
}

export interface AIClient {
    id: string;
    label: string;
    hint: TextKey;
    docs: string;
    steps: (c: Connection) => Step[];
    // How it is told to trust a certificate: the environment variable that
    // names the file, or none where that is not possible.
    caVariable?: string;
    // The provider's servers connect, not the user's computer.
    hosted?: boolean;
}

const CODEX_TOKEN = "PLATYPUS_CODEX_TOKEN";

const json = (value: unknown) => JSON.stringify(value, null, 2);

// ask runs commands with the token in $t. It asks for the token without
// showing it, so that it is in no command and not in the shell's history.
function ask(shell: Shell, commands: string): string {
    switch (shell) {
        case "posix":
            return `printf 'Token: '; read -rs t; echo; ${commands}; unset t`;
        case "fish":
            return `read -s -P 'Token: ' t; ${commands}; set -e t`;
        case "powershell":
            // i18n-ignore: a shell command
            return `$t = (New-Object PSCredential 'x', (Read-Host 'Token' -AsSecureString)).GetNetworkCredential().Password; ${commands}; Remove-Variable t`;
    }
}

// The file a new terminal reads: zsh's, or bash's, which on macOS is
// another one as each terminal there is a login shell.
const START_FILE =
    'if [ -z "$BASH_VERSION" ]; then f=~/.zshrc; elif [ "$(uname)" != Darwin ]; then f=~/.bashrc; ' +
    "elif [ -f ~/.bash_profile ] || [ ! -f ~/.profile ]; then f=~/.bash_profile; else f=~/.profile; fi";

const SAVE_TOKEN: Record<Shell, (variable: string) => string> = {
    posix: (v) => `${START_FILE}; printf '\\nexport ${v}=%s\\n' "$t" >> $f; chmod go= $f`,
    fish: (v) => `set -Ux ${v} $t; chmod go= ~/.config/fish/fish_variables`,
    powershell: (v) => `[Environment]::SetEnvironmentVariable('${v}', $t, 'User')`,
};

// trustCommand sets the variable that names the certificate's file, in
// this terminal and in later ones.
export function trustCommand(variable: string, shell: Shell): string {
    const line = `export ${variable}="$HOME/${CA_FILE}"`;
    switch (shell) {
        case "posix":
            return `${START_FILE}; ${line}; printf '\\n%s\\n' '${line}' >> $f`;
        case "fish":
            return `set -Ux ${variable} "$HOME/${CA_FILE}"`;
        case "powershell":
            // i18n-ignore: a shell command
            return `$env:${variable} = "$HOME\\${CA_FILE}"; [Environment]::SetEnvironmentVariable('${variable}', $env:${variable}, 'User')`;
    }
}

const fromTerminal = (): Step => ({ text: t("account:agents.step.fromTerminal") });

// jsonFile is the server in a JSON file of the user, the token with it.
function jsonFile(file: string, server: object, { shell, ownCertificate }: Connection): Step[] {
    return [
        {
            text: t("account:agents.step.file"),
            file,
            code: json({ mcpServers: { platypus: server } }),
        },
        // On Windows the folder of a user is closed to others already.
        ...(shell === "powershell" ? [] : [{ text: t("account:agents.step.chmod"), code: `chmod 600 ${file}` }]),
        ownCertificate ? fromTerminal() : { text: t("account:agents.step.restart") },
    ];
}

const bearer = (token: string) => ({ Authorization: `Bearer ${token}` });

export const CLIENTS: NonEmpty<AIClient> = [
    {
        id: "claude-code",
        label: "Claude Code",
        hint: "account:agents.hint.claudeCode",
        docs: "https://code.claude.com/docs/en/mcp",
        caVariable: "NODE_EXTRA_CA_CERTS",
        steps: ({ url, shell }) => [
            {
                text: t("account:agents.step.claudeCode"),
                code: ask(
                    shell,
                    `claude mcp add --transport http --scope user platypus ${url} --header "Authorization: Bearer $t"`,
                ),
            },
            { text: t("account:agents.step.check"), code: "claude mcp list" },
        ],
    },
    {
        id: "codex",
        label: "Codex",
        hint: "account:agents.hint.codex",
        docs: "https://developers.openai.com/codex/mcp",
        caVariable: "CODEX_CA_CERTIFICATE",
        steps: ({ url, shell }) => [
            {
                text: t("account:agents.step.codex", { variable: CODEX_TOKEN }),
                code: ask(shell, SAVE_TOKEN[shell](CODEX_TOKEN)),
            },
            {
                text: t("account:agents.step.add"),
                code: `codex mcp add platypus --url ${url} --bearer-token-env-var ${CODEX_TOKEN}`,
            },
            fromTerminal(),
        ],
    },
    {
        id: "cursor",
        label: "Cursor / Grok Build", // i18n-ignore: product names
        hint: "account:agents.hint.cursor",
        docs: "https://cursor.com/docs/context/mcp",
        caVariable: "NODE_EXTRA_CA_CERTS",
        steps: (c) => jsonFile("~/.cursor/mcp.json", { url: c.url, headers: bearer(c.token) }, c),
    },
    {
        id: "vscode",
        label: "VS Code", // i18n-ignore: a product name
        hint: "account:agents.hint.vscode",
        docs: "https://code.visualstudio.com/docs/copilot/reference/mcp-configuration",
        caVariable: "NODE_EXTRA_CA_CERTS",
        steps: (c) =>
            jsonFile("~/.copilot/mcp-config.json", { type: "http", url: c.url, headers: bearer(c.token), tools: ["*"] }, c),
    },
    {
        id: "claude-desktop",
        get label() {
            return t("account:agents.client.claude");
        },
        hint: "account:agents.hint.claude",
        docs: "https://support.claude.com/en/articles/11175166",
        hosted: true,
        steps: ({ url }) => [
            { text: t("account:agents.step.claudeOpen") },
            { text: t("account:agents.step.claudeAddress"), code: url },
            { text: t("account:agents.step.claudeKey") },
        ],
    },
    {
        id: "other",
        get label() {
            return t("account:agents.client.other");
        },
        hint: "account:agents.hint.other",
        docs: "https://modelcontextprotocol.io/docs/develop/connect-remote-servers",
        steps: ({ url, token }) => [
            {
                text: t("account:agents.step.other"),
                file: t("account:agents.step.otherFile"),
                code: json({
                    mcpServers: { platypus: { type: "http", url, headers: bearer(token) } },
                }),
            },
        ],
    },
];

const isLoopback = (host: string) => host === "localhost" || host === "[::1]" || host.startsWith("127.");

// addressProblem is what is wrong with the server's address, if anything.
export function addressProblem(address: string): string | undefined {
    const { protocol, hostname } = new URL(address);
    if (isLoopback(hostname)) {
        return t("account:agents.address.loopback");
    }
    if (protocol === "http:") {
        return t("account:agents.address.http");
    }
    return undefined;
}

// hostedProblem is why a client whose provider connects cannot reach the
// server, as far as the address tells.
export function hostedProblem(address: string, untrusted: boolean): string | undefined {
    const { protocol, hostname, port } = new URL(address);
    if (protocol !== "https:" || port !== "" || isLoopback(hostname) || untrusted) {
        return t("account:agents.address.hosted");
    }
    return undefined;
}
