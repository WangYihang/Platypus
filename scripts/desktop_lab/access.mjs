// Ends the session, the role or the switch while a desktop is open, and says
// when the browser noticed. Then the rows of the activity log.
import { lab, open, sleep } from "./measure.mjs";
process.env.NODE_TLS_REJECT_UNAUTHORIZED = "0";
const api = async (method, path, body, token = lab.token) => {
    const r = await fetch(lab.base + "/api/v1" + path, { method, headers: { authorization: `Bearer ${token}`, "content-type": "application/json" }, body: body && JSON.stringify(body) });
    const text = await r.text();
    if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${text}`);
    return text && JSON.parse(text);
};
const project = lab.project.id;
const username = `op-${Date.now().toString(36)}`;
const user = (await api("POST", "/users", { username, password: lab.password, role: "viewer" })).id;
const cases = {
    "role without the right": () => api("POST", `/projects/${project}/members`, { user_id: user, role: "viewer" }),
    "removed from the project": () => api("DELETE", `/projects/${project}/members/${user}`),
};
for (const [what, act] of Object.entries(cases)) {
    await api("POST", `/projects/${project}/members`, { user_id: user, role: "operator" });
    const { browser, page } = await open("tigervnc", { username });
    await sleep(1000);
    const start = Date.now();
    await act();
    await page.locator("p[role=alert]").first().waitFor({ timeout: 40000 }).catch(() => console.log("STILL OPEN"));
    console.log(`${what}: the desktop ended after ${((Date.now() - start) / 1000).toFixed(1)} s`);
    await browser.close();
}
await sleep(1000);
const rows = await api("GET", `/projects/${project}/activities?limit=50`);
for (const r of (rows.activities ?? rows.items ?? []).filter((r) => r.action.startsWith("desktop")).slice(0, 4)) console.log(JSON.stringify(r));
