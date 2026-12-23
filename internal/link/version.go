package link

// ProtocolVersion is the version of the wire protocol that this binary speaks,
// sent at enrollment and with SysInfoResponse.
//
// Bump it when a field is removed, renamed, renumbered or becomes required,
// and when framing or the meaning of an enum value changes. A new optional
// field, type of stream or kind of RpcRequest needs no bump: an older peer
// ignores the first and rejects the others.
//
// MinSupportedProtocolVersion is the lowest version to talk to; the host list
// marks agents below it. It may trail ProtocolVersion by at most one and never
// rises in the same release, as a rolling upgrade leaves agents of the
// previous release connected (docs/upgrading.md#version-skew). A test holds
// this.
const (
	ProtocolVersion             uint32 = 1
	MinSupportedProtocolVersion uint32 = 1
)
