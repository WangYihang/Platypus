package mesh

import (
	"maps"
	"math"
	"testing"
	"time"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"

	"google.golang.org/protobuf/proto"
)

// buildSignedLSA produces a properly-signed LSA for a fake origin
// so we can test Ingest + routing without standing up real Nodes.
// When origin has a CertPEM (the common case with the cert-bound
// mustIdentity helper) it's included in OriginCertPem so verifiers
// take the cert-bound identity check path.
func buildSignedLSA(t *testing.T, origin *Identity, seq uint64, links ...string) *v2pb.MeshLSA {
	t.Helper()
	linkMsgs := make([]*v2pb.MeshLSA_Link, 0, len(links))
	for _, l := range links {
		linkMsgs = append(linkMsgs, &v2pb.MeshLSA_Link{NodeId: l, Cost: 1})
	}
	return signLSA(t, origin, seq, linkMsgs)
}

// signLSA is buildSignedLSA for links with costs of their own.
func signLSA(t *testing.T, origin *Identity, seq uint64, links []*v2pb.MeshLSA_Link) *v2pb.MeshLSA {
	t.Helper()
	lsa := &v2pb.MeshLSA{
		OriginNodeId:  origin.NodeID,
		Seq:           seq,
		Links:         links,
		Pubkey:        origin.PublicKey,
		OriginCertPem: append([]byte(nil), origin.CertPEM...),
	}
	canon, err := proto.Marshal(lsa)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	lsa.Sig = signBytes(origin.PrivateKey, canon)
	return lsa
}

func TestLSDBIngestRejectsBadSignature(t *testing.T) {
	alice := mustIdentity(t)
	lsa := buildSignedLSA(t, alice, 1, "peer")
	// Tamper with links after signing.
	lsa.Links[0].NodeId = "attacker-inserted"
	db := newLSDB()
	if _, err := db.Ingest(lsa, testCAPool); err == nil {
		t.Fatal("expected signature verification failure")
	}
}

func TestLSDBIngestRejectsPubkeyMismatch(t *testing.T) {
	alice := mustIdentity(t)
	bob := mustIdentity(t)
	lsa := buildSignedLSA(t, alice, 1, "peer")
	lsa.Pubkey = bob.PublicKey // Now origin NodeID doesn't match pubkey.
	db := newLSDB()
	if _, err := db.Ingest(lsa, testCAPool); err == nil {
		t.Fatal("expected pubkey/origin mismatch to be rejected")
	}
}

func TestLSDBIngestIgnoresOlderSeq(t *testing.T) {
	alice := mustIdentity(t)
	db := newLSDB()
	if _, err := db.Ingest(buildSignedLSA(t, alice, 5, "p1"), testCAPool); err != nil {
		t.Fatalf("ingest 5: %v", err)
	}
	changed, err := db.Ingest(buildSignedLSA(t, alice, 3, "p1"), testCAPool)
	if err != nil {
		t.Fatalf("ingest 3: %v", err)
	}
	if changed {
		t.Fatal("expected older seq to be ignored")
	}
}

// TestRouteABVIATR exercises the routing math for a 3-node chain
// A -- B -- C. A can only reach C via B.
func TestComputeRoutesLinearChain(t *testing.T) {
	a := mustIdentity(t)
	b := mustIdentity(t)
	c := mustIdentity(t)

	lsdb := newLSDB()
	// B's LSA says B is connected to A and C.
	if _, err := lsdb.Ingest(buildSignedLSA(t, b, 1, a.NodeID, c.NodeID), testCAPool); err != nil {
		t.Fatalf("ingest B: %v", err)
	}
	// C's LSA says C is connected to B.
	if _, err := lsdb.Ingest(buildSignedLSA(t, c, 1, b.NodeID), testCAPool); err != nil {
		t.Fatalf("ingest C: %v", err)
	}

	// From A's perspective, its only direct peer is B.
	routes := computeRoutes(a.NodeID, lsdb, map[string]struct{}{b.NodeID: {}})
	if got, want := routes[c.NodeID], b.NodeID; got != want {
		t.Fatalf("route to C = %q, want %q", got, want)
	}
	if got, want := routes[b.NodeID], b.NodeID; got != want {
		t.Fatalf("route to B = %q, want %q (direct)", got, want)
	}
}

func TestComputeRoutesNoPath(t *testing.T) {
	a := mustIdentity(t)
	isolated := mustIdentity(t)
	lsdb := newLSDB()
	// A has no direct peers, LSDB is empty → no routes.
	routes := computeRoutes(a.NodeID, lsdb, nil)
	if _, ok := routes[isolated.NodeID]; ok {
		t.Fatal("expected no route to isolated node")
	}
}

func TestLSDBIngestLinkCost(t *testing.T) {
	alice := mustIdentity(t)
	db := newLSDB()
	for i, c := range []struct {
		cost uint32
		ok   bool
	}{{0, true}, {1, true}, {maxLinkCost, true}, {maxLinkCost + 1, false}, {math.MaxUint32, false}} {
		lsa := signLSA(t, alice, uint64(i+1), []*v2pb.MeshLSA_Link{{NodeId: "p1", Cost: 1}, {NodeId: "p2", Cost: c.cost}})
		changed, err := db.Ingest(lsa, testCAPool)
		if changed != c.ok || (err == nil) != c.ok {
			t.Errorf("cost %d: changed %v, err %v", c.cost, changed, err)
		}
	}
}

// routesWithin fails the test when computeRoutes does not return.
func routesWithin(t *testing.T, self string, lsdb *LSDB, direct ...string) map[string]string {
	t.Helper()
	peers := map[string]struct{}{}
	for _, p := range direct {
		peers[p] = struct{}{}
	}
	done := make(chan map[string]string, 1)
	go func() { done <- computeRoutes(self, lsdb, peers) }()
	select {
	case routes := <-done:
		return routes
	case <-time.After(5 * time.Second):
		t.Fatal("computeRoutes did not return")
		return nil
	}
}

// Routing works with any advertised cost, also one that Ingest would
// refuse, and with links of a node to itself.
func TestComputeRoutesCosts(t *testing.T) {
	const top = math.MaxUint32
	link := func(to string, cost uint32) *v2pb.MeshLSA_Link { return &v2pb.MeshLSA_Link{NodeId: to, Cost: cost} }
	for name, c := range map[string]struct {
		links map[string][]*v2pb.MeshLSA_Link
		want  map[string]string
	}{
		"link to itself": {
			links: map[string][]*v2pb.MeshLSA_Link{"b": {link("b", top), link("c", 1)}},
			want:  map[string]string{"b": "b", "c": "b", "d": "d"},
		},
		"costs that add up past 32 bits": {
			links: map[string][]*v2pb.MeshLSA_Link{"b": {link("c", top)}, "d": {link("c", 3)}, "c": {link("e", top)}},
			want:  map[string]string{"b": "b", "c": "d", "d": "d", "e": "d"},
		},
		"the cheaper way, no cost counts as 1": {
			links: map[string][]*v2pb.MeshLSA_Link{"b": {link("c", 3)}, "d": {link("c", 0)}},
			want:  map[string]string{"b": "b", "c": "d", "d": "d"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			lsdb := newLSDB()
			for origin, links := range c.links {
				lsdb.byOrg[origin] = &v2pb.MeshLSA{OriginNodeId: origin, Links: links}
			}
			got := routesWithin(t, "a", lsdb, "b", "d")
			if !maps.Equal(got, c.want) {
				t.Fatalf("routes = %v, want %v", got, c.want)
			}
		})
	}
}

// A node that receives an advertisement with a cost above the limit
// refuses it, keeps the one it has of that origin and goes on routing;
// a link of the origin to itself changes nothing.
func TestNodeIngestLSACosts(t *testing.T) {
	n, err := NewNode(Config{Identity: mustIdentity(t), TrustedCAs: testCAPool}, nil)
	if err != nil {
		t.Fatal(err)
	}
	peer := mustIdentity(t)
	n.links[peer.NodeID] = &Link{PeerNodeID: peer.NodeID}
	done := make(chan struct{})
	go func() {
		defer close(done)
		n.ingestLSA(nil, signLSA(t, peer, 1, []*v2pb.MeshLSA_Link{{NodeId: "far", Cost: 1}, {NodeId: peer.NodeID, Cost: 1}}))
		n.ingestLSA(nil, signLSA(t, peer, 2, []*v2pb.MeshLSA_Link{{NodeId: "other", Cost: 1}, {NodeId: peer.NodeID, Cost: math.MaxUint32}}))
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the node did not finish")
	}
	want := map[string]string{peer.NodeID: peer.NodeID, "far": peer.NodeID}
	if got := n.routes.Snapshot(); !maps.Equal(got, want) {
		t.Fatalf("routes = %v, want %v", got, want)
	}
}

func TestFirstHop(t *testing.T) {
	prev := map[string]string{"b": "a", "c": "b", "d": "c", "x": "y", "y": "x", "z": "gone"}
	for dst, want := range map[string]string{"b": "b", "c": "b", "d": "b", "x": "", "z": "", "none": ""} {
		if got := firstHop(prev, "a", dst); got != want {
			t.Errorf("first hop to %s = %q, want %q", dst, got, want)
		}
	}
}
