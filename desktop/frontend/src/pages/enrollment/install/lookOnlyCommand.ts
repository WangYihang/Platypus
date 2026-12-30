const OPTION = "PLATYPUS_LOOK_ONLY";

// withLookOnly is an install command that also sets the host to look only.
// The agent takes the option from its environment, and keeps it. "env" does
// it in every shell, csh and fish too, and also after "sudo". The command for
// Windows may be pasted into cmd as well as PowerShell, so that has neither a
// $ nor a quote. Undefined for a command of another form: one without the
// option must not look as if it had it.
export function withLookOnly(command: string): string | undefined {
    if (command.startsWith("sh -c ")) return `env ${OPTION}=1 ${command}`;
    const script = /^(?:powershell|pwsh) -ExecutionPolicy Bypass -Command "(?:& \{ )?/.exec(command)?.[0];
    // i18n-ignore: a command
    return script && `${script}Set-Item Env:${OPTION} 1; ${command.slice(script.length)}`;
}
