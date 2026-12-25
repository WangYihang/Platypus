import { routes } from "../api/routes";
import { serve } from "../api/server";
import { signIn } from "./session";
import { DemoSocket } from "./sockets";

// A test reads which requests nothing here answers.
const unanswered: string[] = [];
window.fetch = serve(routes, (request) => unanswered.push(request));
window.WebSocket = DemoSocket as unknown as typeof WebSocket;
Object.assign(window, { unanswered });

signIn();
void import("@/main");
