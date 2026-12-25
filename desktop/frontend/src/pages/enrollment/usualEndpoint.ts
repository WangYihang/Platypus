import { getServerInfo } from "../../lib/api";
import { getSession } from "../../lib/auth";

// A URL leaves out the usual port, but agents need one.
const withPort = (u: URL) => `${u.hostname}:${u.port || "443"}`;

// usualEndpoint is where agents reach the server: what it says itself, else the address one
// signed in at. That of the page is no use: the desktop app's is no server. "" if unknown.
export async function usualEndpoint(): Promise<string> {
    const session = getSession();
    const signedInAt = session ? withPort(new URL(session.serverURL)) : "";
    try {
        return (await getServerInfo()).public_addr || signedInAt;
    } catch {
        return signedInAt;
    }
}
