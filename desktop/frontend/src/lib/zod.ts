// oxlint-disable-next-line eslint/no-restricted-imports
import { z } from "zod";

// Import z from here, never from "zod". The Content-Security-Policy forbids eval, and zod
// tries `new Function("")`, which is reported as a violation on every page. jitless skips
// that. This way zod is also no part of the first load.
z.config({ jitless: true });

export { z };
