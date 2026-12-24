const SOON_MS = 14 * 86_400_000;

/** Whether a token that still works ends within two weeks. */
export function endsSoon(expiresAt: string, now = Date.now()): boolean {
    const left = Date.parse(expiresAt) - now;
    return left > 0 && left < SOON_MS;
}
