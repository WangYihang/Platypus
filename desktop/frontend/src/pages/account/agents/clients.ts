import { CA_FILE } from "@/lib/clientSetup";

// The AI clients the connect page writes a configuration for. Formats are
// from each client's documentation (docs), read on FORMATS_READ.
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
    hint: string;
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
            return `$env:${variable} = "$HOME\\${CA_FILE}"; [Environment]::SetEnvironmentVariable('${variable}', $env:${variable}, 'User')`;
    }
}

const FROM_TERMINAL = "Quit the app if it is open, and start it from a new terminal, so that it sees the variable.";

// jsonFile is the server in a JSON file of the user, the token with it.
function jsonFile(file: string, server: object, { shell, ownCertificate }: Connection): Step[] {
    return [
        {
            text: "Add this to the file. If it has servers already, add the platypus part to them. The token is in it: never put this file into a repository.",
            file,
            code: json({ mcpServers: { platypus: server } }),
        },
        // On Windows the folder of a user is closed to others already.
        ...(shell === "powershell" ? [] : [{ text: "Let nobody else on this computer read it.", code: `chmod 600 ${file}` }]),
        { text: ownCertificate ? FROM_TERMINAL : "Quit the app if it is open, and start it again." },
    ];
}

const bearer = (token: string) => ({ Authorization: `Bearer ${token}` });

export const CLIENTS: readonly AIClient[] = [
    {
        id: "claude-code",
        label: "Claude Code",
        hint: "One command in a terminal",
        docs: "https://code.claude.com/docs/en/mcp",
        caVariable: "NODE_EXTRA_CA_CERTS",
        steps: ({ url, shell }) => [
            {
                text: "Run this and paste the token when it asks. Claude Code keeps it in its own settings file.",
                code: ask(
                    shell,
                    `claude mcp add --transport http --scope user platypus ${url} --header "Authorization: Bearer $t"`,
                ),
            },
            { text: "Check the connection.", code: "claude mcp list" },
        ],
    },
    {
        id: "codex",
        label: "Codex",
        hint: "Command line, desktop app and editor extension",
        docs: "https://developers.openai.com/codex/mcp",
        caVariable: "CODEX_CA_CERTIFICATE",
        steps: ({ url, shell }) => [
            {
                text: `Run this and paste the token when it asks. It is kept in the environment variable ${CODEX_TOKEN}, for you alone.`,
                code: ask(shell, SAVE_TOKEN[shell](CODEX_TOKEN)),
            },
            {
                text: "Add the server.",
                code: `codex mcp add platypus --url ${url} --bearer-token-env-var ${CODEX_TOKEN}`,
            },
            { text: FROM_TERMINAL },
        ],
    },
    {
        id: "cursor",
        label: "Cursor / Grok Build",
        hint: "Cursor is called Grok Build since November 2026",
        docs: "https://cursor.com/docs/context/mcp",
        caVariable: "NODE_EXTRA_CA_CERTS",
        steps: (c) => jsonFile("~/.cursor/mcp.json", { url: c.url, headers: bearer(c.token) }, c),
    },
    {
        id: "vscode",
        label: "VS Code",
        hint: "GitHub Copilot, also on the command line",
        docs: "https://code.visualstudio.com/docs/copilot/reference/mcp-configuration",
        caVariable: "NODE_EXTRA_CA_CERTS",
        steps: (c) =>
            jsonFile("~/.copilot/mcp-config.json", { type: "http", url: c.url, headers: bearer(c.token), tools: ["*"] }, c),
    },
    {
        id: "claude-desktop",
        label: "Claude app",
        hint: "claude.ai, desktop and phone. Anthropic keeps the token.",
        docs: "https://support.claude.com/en/articles/11175166",
        hosted: true,
        steps: ({ url }) => [
            { text: "In Claude, open the connectors page and choose Add, then Add custom connector. In a Team or Enterprise plan only an owner can, and everyone who uses the connector then acts as you here." },
            { text: "Enter this address.", code: url },
            { text: "Under Sign-in method choose API key, paste the token, and send it as Authorization: Bearer. Anthropic keeps the token." },
        ],
    },
    {
        id: "other",
        label: "Another client",
        hint: "Any client that can send a header",
        docs: "https://modelcontextprotocol.io/docs/develop/connect-remote-servers",
        steps: ({ url, token }) => [
            {
                text: "This is the usual form; the client's documentation says where it goes. The token is in it: never put this file into a repository.",
                file: "MCP settings of the client",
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
        return "This address works only on the computer the server runs on. To connect from another one, open this page under the address others use.";
    }
    if (protocol === "http:") {
        return "This address is not encrypted. The token and all that the agent reads can be read on the way.";
    }
    return undefined;
}

// hostedProblem is why a client whose provider connects cannot reach the
// server, as far as the address tells.
export function hostedProblem(address: string, untrusted: boolean): string | undefined {
    const { protocol, hostname, port } = new URL(address);
    if (protocol !== "https:" || port !== "" || isLoopback(hostname) || untrusted) {
        return "Needs a server on the internet, on port 443 and with a trusted certificate: Anthropic's servers connect, not your computer.";
    }
    return undefined;
}
