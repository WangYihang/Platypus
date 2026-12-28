# Echo plugin

The reference Platypus plugin: takes a string, returns the same
string. Useful as a smoke test that the runtime + signing + install
pipeline are wired up end-to-end on a target host.

This is the canonical "read me first" example for plugin authoring —
the smallest thing that compiles, signs, installs, and runs.

## Prerequisites

```
rustup target add wasm32-unknown-unknown
go build -o ./build/platypus-cli ./cmd/platypus-cli  # from repo root
```

## Build

```
cargo build --release --target wasm32-unknown-unknown
```

The .wasm lands at `target/wasm32-unknown-unknown/release/echo.wasm`.

## Sign

You'll need a publisher key the target agent will trust. Generate one
once:

```
platypus-cli plugin keygen \
    --out-secret  ~/.platypus/keys/me.secret \
    --out-public  ~/.platypus/keys/me.pub
```

The **public** key goes with every install. An administrator of the server has to trust it first, under
**Admin → Plugin publishers**.

Ids under `com.platypus.` are reserved for the plugins that come with
Platypus: to install the build with your own key, first give it an id of
your own in `plugin.yaml`. Then sign it:

```
platypus-cli plugin sign \
    --key  ~/.platypus/keys/me.secret --set-key-id \
    --manifest plugin.yaml \
    --wasm target/wasm32-unknown-unknown/release/echo.wasm
```

This writes `target/wasm32-unknown-unknown/release/echo.wasm.minisig`
next to the .wasm.

## Install on an agent

**Install from files** on the host's **Plugins** page, or `platypus-cli plugin install`: see
[the guide](../../../docs/plugins/AUTHORS.md#6-build--sign--ship).

## Verify

After install, invoke from the server side:

```
curl -X POST .../api/v1/projects/<pid>/agents/bulk/plugin_call \
    -H 'Authorization: Bearer <token>' -H 'Content-Type: application/json' \
    -d '{"agent_ids":["<agent-id>"],"plugin_id":"<your id>","method":"echo","payload":"aGVsbG8="}'
```

The `payload` in the answer is the same: `hello` in base64.
