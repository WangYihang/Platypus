import { getSession } from "./auth";

// A URL leaves out the usual port, but agents need one.
export const withPort = (u: URL) => `${u.hostname}:${u.port || "443"}`;

// serverAddress is HOST:PORT of the server as this browser reaches it, "" where
// agents could not use that: without HTTPS, or on this machine alone. It is not
// the page's own address, which in the desktop app is no server.
export function serverAddress(): string {
    const session = getSession();
    if (!session || !URL.canParse(session.serverURL)) return "";
    const url = new URL(session.serverURL);
    const local = /^(localhost|127\..*|\[::1\])$/.test(url.hostname);
    return url.protocol === "https:" && !local ? withPort(url) : "";
}

// quickTunnel is a random name of Cloudflare. Once it is replaced it never comes
// back to this server, but may go to somebody else's.
export const quickTunnel = (a: string) => /\.trycloudflare\.com:\d+$/i.test(a);

export const sameAddress = (a: string, b: string) => a.toLowerCase() === b.toLowerCase();
