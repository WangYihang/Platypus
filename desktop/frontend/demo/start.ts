import { routes } from "./api/routes";
import { serve } from "./api/server";
import { chooseLanguage, signIn } from "./install/session";
import { DemoSocket } from "./install/sockets";

// A test reads which requests nothing here answers.
const unanswered: string[] = [];
window.fetch = serve(routes, (request) => unanswered.push(request));
window.WebSocket = DemoSocket as unknown as typeof WebSocket;
Object.assign(window, { unanswered });

chooseLanguage();
signIn();
void import("@/main");
