import { z } from "@/lib/zod";
import { t } from "@/i18n";

// The schemas of the two forms. What is optional may be missing, the server has the
// defaults; an empty number field is undefined.

export const installSchema = z.object({
    server_endpoint: z.string().min(1, { error: () => t("enrollment:form.required") }),
    target_os: z.string().optional(),
    target_arch: z.string().optional(),
    ttl_seconds: z.number().int().positive().optional(),
    max_uses: z.number().int().positive().optional(),
    auto_approve: z.boolean().optional(),
});
export type InstallFormValues = z.infer<typeof installSchema>;

export const patSchema = z.object({
    description: z.string().optional(),
    ttl_seconds: z.number().int().positive().optional(),
    max_uses: z.number().int().positive().optional(),
    binding_machine_id: z.string().optional(),
});
export type PATFormValues = z.infer<typeof patSchema>;
