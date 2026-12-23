package server

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"time"

	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/mesh"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// meshPeerVerifier refuses mesh peers whose certificate this server
// did not issue for projectID, or has revoked: the same check the
// agent link applies.
func meshPeerVerifier(db *storage.DB, projectID string) mesh.PeerVerifier {
	v := authn.NewAgentVerifier(authn.ProjectCA(db), db)
	return func(ctx context.Context, leaf *x509.Certificate) error {
		return v.VerifyMeshPeer(ctx, projectID, leaf)
	}
}

// issueServerMeshLeaf self-issues the server's mesh leaf for pub
// (SAN platypus://agent/server). It lasts pki.ServerCertTTL, minted
// afresh at every start and before it ends (renewMeshCert), whatever
// --agent-cert-ttl says.
func issueServerMeshLeaf(ctx context.Context, pkiSvc *pki.Service, projectID string, pub ed25519.PublicKey) (*pki.IssueResult, error) {
	return pkiSvc.IssueAgentCert(ctx, pki.IssueInput{
		ProjectID: projectID, AgentID: "server", AgentPubKey: pub, Reason: "admin", TTL: pki.ServerCertTTL,
	})
}

// startMeshIfEnabled is tryStartServerMesh when the mesh is turned on.
func startMeshIfEnabled(ctx context.Context, db *storage.DB, pkiSvc *pki.Service, cfg *config.Options, publicAddr string, settingsReg *settings.Registry) *mesh.Node {
	if !settingsReg.MeshEnabled() {
		log.L.Info("mesh_off", "hint", "turn it on in Admin, Settings, Mesh and restart the server")
		return nil
	}
	return tryStartServerMesh(ctx, db, pkiSvc, cfg, publicAddr, settingsReg)
}

// tryStartServerMesh self-issues a cert-bound mesh identity for the
// server against the configured project CA and starts the mesh
// node. Any step failure is logged and returns nil — mesh is
// optional; we never abort server startup over it.
//
// Project scoping: cfg.MeshProjectID picks which project's CA to
// chain the server's leaf to. Agents in the same project will
// trust the resulting identity via the same CA.
func tryStartServerMesh(ctx context.Context, db *storage.DB, pkiSvc *pki.Service, cfg *config.Options, publicAddr string, settingsReg *settings.Registry) *mesh.Node {
	projectID := cfg.MeshProjectID
	if projectID == "" {
		log.Error("mesh: --mesh-project is required for the server to self-issue a leaf cert; skipping")
		return nil
	}
	// Ensure (or create) the project CA, then self-issue a leaf
	// with SAN "platypus://agent/server". createdBy points at the
	// seeded system user so the project_ca.created_by_user FK resolves.
	if _, err := pkiSvc.EnsureCA(ctx, projectID, storage.SystemUserID); err != nil {
		log.Error("mesh: ensure project CA for %q: %v", projectID, err)
		return nil
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		log.Error("mesh: generate server identity key: %v", err)
		return nil
	}
	// issued_certs.issued_reason CHECK constraint (migration 000005)
	// accepts enroll | rotation | reissue | admin. "admin" is the
	// closest fit for a server-originated, non-enrollment self-issue
	// — the server is acting on its own authority to mint a mesh
	// identity. Use it rather than introducing a new enum value,
	// which would need a SQLite-flavour table-recreate migration.
	leaf, err := issueServerMeshLeaf(ctx, pkiSvc, projectID, pub)
	if err != nil {
		log.Error("mesh: self-issue server leaf: %v", err)
		return nil
	}
	certPEM, caPEM := leaf.CertPEM, leaf.CAPem
	keyDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		log.Error("mesh: marshal server key: %v", err)
		return nil
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	meshID, err := mesh.LoadIdentityFromCert([]byte(certPEM), keyPEM)
	if err != nil {
		log.Error("mesh: load self identity: %v", err)
		return nil
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(caPEM)) {
		log.Error("mesh: parse project CA PEM")
		return nil
	}

	// Bootstrap target + advertise addr both default to the server's
	// own external_addr — it's the one address every agent already
	// knows how to reach. Operators with multi-server federation needs
	// can override these via the SettingsRegistry; the YAML-side knobs
	// were deemed runtime-policy and moved out of bootstrap config.
	bootstrapTarget := publicAddr
	var advertise []string
	if publicAddr != "" {
		advertise = []string{publicAddr}
	}
	node, err := mesh.NewNode(mesh.Config{
		Identity:       meshID,
		TrustedCAs:     pool,
		ListenAddr:     "", // listener is the unified ingress
		AdvertiseAddrs: advertise,
		// Peers, DiscoveryLAN, DiscoveryInterval all flow through
		// the SettingsRegistry; cfg-side defaults are gone.
		Role:             "server",
		DiscoveryLAN:     true,
		ProjectID:        projectID,
		VerifyPeer:       meshPeerVerifier(db, projectID),
		BootstrapEnabled: bootstrapTarget != "",
		BootstrapTarget:  bootstrapTarget,
		Settings:         settingsReg,
	}, nil)
	if err != nil {
		log.Error("mesh: NewNode: %v", err)
		return nil
	}
	if err := node.Start(ctx); err != nil {
		log.Error("mesh: start: %v", err)
		return nil
	}
	go keepCert(ctx, "mesh", func(ctx context.Context) error {
		return renewMeshCert(ctx, node, time.Now(), func(ctx context.Context) (string, error) {
			leaf, err := issueServerMeshLeaf(ctx, pkiSvc, projectID, pub)
			if err != nil {
				return "", err
			}
			return leaf.CertPEM, nil
		})
	})
	log.Success("Mesh enabled: node_id=%s advertise=%v", node.NodeID(), advertise)
	return node
}
