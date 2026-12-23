package agent

// SigningPublicKey is the Ed25519 public key, in raw base64, that signs the
// manifest of agent releases. The agent installs nothing whose manifest it did
// not sign. It is set at build time with -ldflags (AGENT_SIGNING_PUBKEY in
// Taskfile.yml, .goreleaser.yaml). An agent built without it does not upgrade
// itself.
//
// There is no rotation yet: a release with the new key has to reach every
// agent, signed with the old one, before anything is signed with the new.
var SigningPublicKey string
