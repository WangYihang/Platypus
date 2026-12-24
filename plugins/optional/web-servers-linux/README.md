# web-servers-linux

The optional plugin `io.github.wangyihang.web-servers`:
[guide](../../../docs/plugins/WEB_SERVERS.md), [design](../../../docs/design/web-servers.md).

    cargo test
    cargo build --release --target wasm32-unknown-unknown

It is not signed. Its publisher signs a copy with a key of their own
([how](../../../docs/plugins/AUTHORS.md#4-generate-a-publisher-key)) and adds it to the official
directory ([how](../../../docs/plugins/PUBLISHING.md)).
