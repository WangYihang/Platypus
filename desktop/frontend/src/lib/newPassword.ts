import { useQuery } from "@tanstack/react-query";

import { t } from "@/i18n";

import { ApiError } from "./apiError";
import { getSession, probeServer } from "./auth";
import { humanizeError } from "./humanizeError";
import { qk } from "./queryKeys";
import { defaultServerURL } from "./servers";

/** What a server from before the setting asks for. */
const BEFORE = 8;

/** The fewest characters that the server takes in a new password: without an
 *  address, the server the user is signed in to. */
export function useShortestPassword(url = getSession()?.serverURL ?? defaultServerURL()): number {
    const { data } = useQuery({ queryKey: qk.authInfo(url), queryFn: () => probeServer(url), enabled: URL.canParse(url), retry: false });
    return data?.min_password_length ?? BEFORE;
}

/** Counts characters as the server does. */
export const longEnough = (password: string, shortest: number) => Array.from(password).length >= shortest;

export const tooShort = (shortest: number) => t("common:password.min", { count: shortest });

/** Why the server does not take the new password, to be shown at its field. */
export function passwordRefused(e: unknown): string | undefined {
    const about = e instanceof ApiError && e.status === 400 && /^(the password (must have at least|is too long)|this password is) /.test(e.message);
    return about ? humanizeError(e) : undefined;
}
