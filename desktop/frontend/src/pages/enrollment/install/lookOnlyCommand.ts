const OPTION = "PLATYPUS_LOOK_ONLY";

// withLookOnly is an install command that also sets the host to look only.
// The agent takes the option from its environment, and keeps it. "env" does
// it in every shell, csh and fish too, and also after "sudo". The command for
// Windows may be pasted into cmd as well as PowerShell, so that has neither a
// $ nor a quote. Undefined for a command of another form: one without the
// option must not look as if it had it.
//
// The install script checks that the agent it downloads knows the option. The
// command of a bundle starts one that is there already, so it checks that.
export function withLookOnly(command: string): string | undefined {
    const bundle = /platypus-agent(?:\.exe)? /.test(command);
    const unix = "sh -c '";
    if (command.startsWith(unix)) {
        // i18n-ignore: a command
        const check = `platypus-agent --help | grep -q ${OPTION} || { echo "platypus: this agent cannot be set to look only" >&2; exit 1; }; `;
        return `env ${OPTION}=1 ${unix}${bundle ? check : ""}${command.slice(unix.length)}`;
    }
    const script = /^(?:powershell|pwsh) -ExecutionPolicy Bypass -Command "(?:& \{ )?/.exec(command)?.[0];
    if (!script) return undefined;
    // i18n-ignore: a command
    const check = `if (-not (platypus-agent.exe --help | Select-String ${OPTION})) { throw 'platypus: this agent cannot be set to look only' }; `;
    // i18n-ignore: a command
    return `${script}Set-Item Env:${OPTION} 1; ${bundle ? check : ""}${command.slice(script.length)}`;
}
