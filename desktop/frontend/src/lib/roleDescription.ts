import { translated } from "@/i18n";

/** The description of a role. The texts are by the English that the server
 *  starts with, so one that an administrator wrote is shown as it is. */
export const roleDescription = ({ description = "" }: { description?: string } = {}) => translated("common:roleDescriptions", description, description);
