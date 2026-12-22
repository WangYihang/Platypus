// The AI clients the connect page writes a configuration for. Formats are
// from each client's documentation (docs), read on FORMATS_READ.
export const FORMATS_READ = "2026-12-22";

export type OS = "unix" | "windows";

export interface Connection {
    url: string;
    token: string;
    os: OS;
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

const json = (value: unknown) => JSON.stringify(value, null, 2);

// Asks for the token without showing it, so that it is in no command and
// not in the shell's history.
const ASK: Record<OS, string> = {
    unix: `printf 'Token: '; read -rs t; echo;`,
    windows: `$t = (New-Object PSCredential 'x', (Read-Host 'Token' -AsSecureString)).GetNetworkCredential().Password;`,
};

function saveToken(variable: string, os: OS): Step {
    const command =
        os === "unix"
            ? `${ASK.unix} printf '\\nexport ${variable}=%s\\n' "$t" >> ~/.\${SHELL##*/}rc; chmod go= ~/.\${SHELL##*/}rc; unset t`
            : `${ASK.windows} [Environment]::SetEnvironmentVariable('${variable}', $t, 'User'); Remove-Variable t`;
    return {
        text: `Run this and paste the token when it asks. It is kept in the environment variable ${variable}, for you alone.`,
        code: command,
    };
}

const RESTART = "Quit the app if it is open, and start it from a new terminal, so that it sees the variable.";

export const CLIENTS: readonly AIClient[] = [
    {
        id: "claude-code",
        label: "Claude Code",
        hint: "One command in a terminal",
        docs: "https://code.claude.com/docs/en/mcp",
        caVariable: "NODE_EXTRA_CA_CERTS",
        steps: ({ url, os }) => [
            {
                text: "Run this and paste the token when it asks. Claude Code keeps it in its own settings file.",
                code:
                    `${ASK[os]} claude mcp add --transport http --scope user platypus ${url} --header "Authorization: Bearer $t"; ` +
                    (os === "unix" ? "unset t" : "Remove-Variable t"),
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
        steps: ({ url, os }) => [
            saveToken("PLATYPUS_CODEX_TOKEN", os),
            {
                text: "Add the server.",
                code: `codex mcp add platypus --url ${url} --bearer-token-env-var PLATYPUS_CODEX_TOKEN`,
            },
            { text: RESTART },
        ],
    },
    {
        id: "cursor",
        label: "Cursor / Grok Build",
        hint: "Cursor is called Grok Build since November 2026",
        docs: "https://cursor.com/docs/context/mcp",
        caVariable: "NODE_EXTRA_CA_CERTS",
        steps: ({ url, os }) => [
            saveToken("PLATYPUS_CURSOR_TOKEN", os),
            {
                text: "Add this to the file. If it has servers already, add the platypus part to them.",
                file: "~/.cursor/mcp.json",
                code: json({
                    mcpServers: {
                        platypus: { url, headers: { Authorization: "Bearer ${env:PLATYPUS_CURSOR_TOKEN}" } },
                    },
                }),
            },
            { text: RESTART },
        ],
    },
    {
        id: "vscode",
        label: "VS Code",
        hint: "GitHub Copilot, also on the command line",
        docs: "https://code.visualstudio.com/docs/copilot/reference/mcp-configuration",
        caVariable: "NODE_EXTRA_CA_CERTS",
        steps: ({ url, os }) => [
            saveToken("PLATYPUS_VSCODE_TOKEN", os),
            {
                text: "Add this to the file. If it has servers already, add the platypus part to them.",
                file: "~/.copilot/mcp-config.json",
                code: json({
                    mcpServers: {
                        platypus: {
                            type: "http",
                            url,
                            headers: { Authorization: "Bearer ${PLATYPUS_VSCODE_TOKEN}" },
                            tools: ["*"],
                        },
                    },
                }),
            },
            { text: RESTART },
        ],
    },
    {
        id: "claude-desktop",
        label: "Claude app",
        hint: "claude.ai, desktop and phone",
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
                text: "This is the usual form; the client's documentation says where it goes. The token is in it: keep the file to yourself.",
                file: "MCP settings of the client",
                code: json({
                    mcpServers: { platypus: { type: "http", url, headers: { Authorization: `Bearer ${token}` } } },
                }),
            },
        ],
    },
];

const isLoopback = (host: string) => host === "localhost" || host === "[::1]" || /^127\./.test(host);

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
