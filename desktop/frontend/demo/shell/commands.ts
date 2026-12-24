import type { Commands } from "./command";
import { fileCommands } from "./files";
import { miscCommands } from "./misc";
import { networkCommands } from "./network";
import { packageCommands } from "./packages";
import { sed } from "./sed";
import { serviceCommands } from "./services";
import { systemCommands } from "./system";
import { textCommands } from "./text";

export const commands: Commands = { ...fileCommands, ...textCommands, sed, ...systemCommands, ...serviceCommands, ...networkCommands, ...packageCommands, ...miscCommands };
