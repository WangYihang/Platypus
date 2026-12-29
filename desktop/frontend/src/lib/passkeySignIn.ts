import { fetchWithin } from "./answer";
import { errorOf, signInRefusal } from "./apiError";
import { type NewSession, adoptSession } from "./auth";
import { ceremony } from "./ceremony";

async function post<T>(server: string, path: string, body: unknown): Promise<T> {
    const init = { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) };
    return fetchWithin(`${server}/api/v1/auth/passkey${path}`, init, async (r) => {
        if (!r.ok) throw await errorOf(r);
        return (await r.json()) as T;
    });
}

/** Whether somebody has a passkey for this address. */
export const anyPasskey = (server: string): Promise<boolean> =>
    fetchWithin(`${server}/api/v1/auth/info?address=${encodeURIComponent(location.host)}`, {}, async (r) => r.ok && !!((await r.json()) as { passkeys?: boolean }).passkeys);

/** Signs in with one: no name, no password. */
export async function signInWithPasskey(server: string): Promise<void> {
    const [{ signWithPasskey }, options] = await Promise.all([
        ceremony(),
        post<PublicKeyCredentialRequestOptionsJSON>(server, "/options", { address: location.host }),
    ]);
    const credential = await signWithPasskey(options);
    const session = await post<NewSession>(server, "", { credential }).catch((e: unknown) => {
        throw signInRefusal(e);
    });
    adoptSession(server, session);
}
