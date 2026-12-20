import { z } from "zod";

// The server's Content-Security-Policy forbids eval. Zod probes for it
// with `new Function("")` to decide whether to compile schemas, and
// the refused probe is reported as a CSP violation on every page.
// jitless skips the probe; parsing takes the same interpreted path it
// would take after the refusal.
z.config({ jitless: true });
