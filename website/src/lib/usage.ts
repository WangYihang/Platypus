// The usage statistics of servers whose administrators agreed: the fields,
// which server and receiver read too, and the totals that the receiver publishes.
import { z } from "astro/zod";
import { read, readJson } from "./data.ts";

const Why = z.object({ en: z.string(), zh: z.string() });
const Field = z.object({ name: z.string(), why: Why, value: z.number().optional(), one: z.array(z.string()).optional(), some: z.array(z.string()).optional(), shown: z.array(z.string()).optional() });
const Fields = z.object({ fields: z.array(Field), publish: z.object({ servers: z.number(), servers_with_value: z.number(), round_share_to: z.number(), round_servers_to: z.number() }) });
export const readUsageFields = () => readJson(Fields, "internal/usage/fields.json");
/** What a field can be, as the page shows it. */
export const valuesOf = ({ shown, one, some, value }: z.infer<typeof Field>) => shown ?? one ?? some ?? [String(value)];

/** Where a release sends to, or "" as long as none does. */
export const usageAddress = (script = read("scripts/release.sh")) => /^USAGE_ADDRESS="(.*)"$/m.exec(script)?.[1] ?? "";
export const inUse = () => usageAddress() !== "";

/** The answer of the receiver: 0 servers stands for fewer than the minimum. */
export const UsageTotals = z.object({ week: z.iso.date(), servers: z.int().nonnegative(), fields: z.record(z.string(), z.array(z.tuple([z.string().max(40), z.number().min(0).max(100)]))) });
export type UsageTotals = z.infer<typeof UsageTotals>;
/** The totals, or null when there is no receiver or it did not answer. */
export const readUsage = () => readJson(UsageTotals.nullable(), "website/.usage.json");
