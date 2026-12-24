# Streams handled by a plugin

**Status: draft.** The first part describes what the agent does today. The
open questions at the end are not decided, and the interface for plugins may
still change with them.

A plugin's method takes one input and returns one output. A terminal, a file
transfer or a forwarded connection is a stream: it lasts for minutes, moves
more data than fits in memory, and both sides send. A plugin can handle such a
stream too.

## What is there today

**The manifest** names each stream and the wasm export that handles it:

```yaml
streams:
  - name: echo
    stream_type: STREAM_TYPE_PLUGIN_STREAM
    host_handler: wasm:echo
```

There are two kinds, by `stream_type`:

| Kind | Used by | On the wire |
| --- | --- | --- |
| `STREAM_TYPE_PLUGIN_STREAM` (10) | `examples/plugins/echo-stream`; no part of the product opens one yet | `PluginStreamRequest` names the plugin and the stream, then `PluginStreamFrame` (data, end or error) in both directions |
| A typed stream, for example `STREAM_TYPE_FILE_READ` | `sys-files-read`, `sys-files-write`, `sys-process` | The messages of that type, each with its length in front. The plugin encodes and decodes them |

**The host functions** `host_stream_read`, `host_stream_write` and
`host_stream_close` work on the stream the method was called for; they take no
id and need no capability of their own. An empty read is the end. Outside of a
stream they return `stream_not_active`. In a typed stream one message has at
most 1 MiB, and the end of the method ends the stream.

**Memory.** In a typed stream the block a host function returned is valid until
the plugin's next host call. Then the agent frees it, so that `max_memory_mb`
does not limit how much a stream moves. Copy what you keep; `#[host_fn]` of the
Rust PDK does.

**The plugin decides, the host moves the bytes.** Wasm has one thread, so a
plugin cannot read and write at the same time, as a terminal needs. It checks
the request and starts the process or the connection (`host_process_spawn`,
`host_net_dial`). `host_process_relay` or `host_net_relay` then moves the data
in both directions and returns when it is over. In a `FILE_READ`,
`host_fs_read_range` with `to_stream` sends the header and the contents of a file. All of them
work in typed streams only. What a plugin leaves open is closed when its instance is.

**Instances.** A stream holds one instance of the plugin until it ends. Other
calls and streams use the other instances; see `max_instances` in
[AUTHORS.md](../plugins/AUTHORS.md#3-write-the-manifest).

**The end.** When the caller closes the stream or the link breaks, a read
returns nothing or an error, and the method should return. A `PLUGIN_STREAM`
answers with an error frame when it cannot start, for example because the plugin
is disabled. When the method fails later, the caller sees an ordinary end, and
the reason is only in the agent's log.

## Not decided

1. **Backpressure.** `host_stream_write` waits until there is room. A plugin
   cannot ask how much is accepted, or do something else meanwhile. Is that
   enough for a plugin without a relay?
2. **Limits for one stream.** The manifest has none for the duration or the
   bytes of a stream. `max_invocation_ms` counts for the whole stream, as it
   does for a call; `sys-process` sets one hour.
3. **Reading and writing at the same time.** It needs threads in wasm, fibers
   in the PDK, or a relay for every new kind of stream, as today.
4. **Errors.** How the caller of a `PLUGIN_STREAM` learns that the method failed.
5. **Who may open a `PLUGIN_STREAM`.** Which permission it needs on the server,
   and whether it is shown when somebody installs the plugin.

## See also

- [AUTHORS.md](../plugins/AUTHORS.md): methods and host functions
- [SECURITY.md](../plugins/SECURITY.md): capabilities
