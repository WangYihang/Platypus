// The totals of the usage statistics, for their page. The build asks the
// receiver (receiver/worker.ts) and writes the answer to .usage.json. There is
// no saved copy: without an answer, the page says that it has no numbers.
import { checked } from "../src/lib/data.ts";
import { UsageTotals, usageAddress } from "../src/lib/usage.ts";
import { reason } from "../src/lib/util.ts";
import { inTime, writeJson } from "./github.ts";

const WHO = "the receiver of the usage statistics";

/** What the receiver publishes, or null. Never fails because of it. */
export async function askTotals(address: string): Promise<UsageTotals | null> {
    if (!address) return null;
    try {
        return await inTime(WHO, async (signal) => {
            const answer = await fetch(address, { signal, redirect: "error" });
            if (!answer.ok) throw new Error(`${WHO} answered ${answer.status}`);
            return checked(UsageTotals, await answer.json(), "the totals");
        });
    } catch (e) {
        console.log(`usage: no numbers (${reason(e)})`);
        return null;
    }
}

/** Writes .usage.json for the build. */
export const prepareUsage = async () => writeJson("website/.usage.json", await askTotals(usageAddress()));
