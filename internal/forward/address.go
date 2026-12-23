// Package forward is port forwarding through an agent (#491): which
// targets a project allows, the agent's connection to one, and the
// stream that carries it over the link. docs/design/port-forwarding.md.
package forward

import (
	"net/netip"
	"slices"

	"github.com/WangYihang/Platypus/internal/ipranges"
)

// metadata are the services from which a cloud machine gets its own
// credentials. Only a network in the list opens them, not a name: whoever
// answers for the name would choose.
var metadata = ipranges.Parse(
	// AWS, with IPv6 for metadata and containers; most others too.
	// docs.aws.amazon.com/AWSEC2/latest/UserGuide/instancedata-data-retrieval.html
	"169.254.169.254/32", "fd00:ec2::/32",
	// AWS ECS. docs.aws.amazon.com/sdkref/latest/guide/feature-container-credentials.html
	"169.254.170.2/32",
	// AWS EKS. docs.aws.amazon.com/eks/latest/userguide/pod-identities.html
	"169.254.170.23/32",
	// Tencent. cloud.tencent.com/document/product/248/44702
	"169.254.0.23/32", "169.254.10.10/32",
	// Alibaba. www.alibabacloud.com/help/en/ecs/user-guide/view-instance-metadata
	"100.100.100.200/32",
	// Azure. learn.microsoft.com/en-us/azure/virtual-network/what-is-ip-address-168-63-129-16
	"168.63.129.16/32",
	// Oracle. docs.oracle.com/en-us/iaas/Content/Compute/Tasks/gettingmetadata.htm
	"fd00:c1::a9fe:a9fe/128",
	// Oracle Classic. docs.oracle.com/en/cloud/iaas/compute-iaas-cloud/stcsg/retrieving-instance-metadata.html
	"192.0.0.192/32",
	// Akamai. techdocs.akamai.com/cloud-computing/docs/access-the-metadata-service-api
	"fd00:a9fe:a9fe::1/128",
	// Scaleway. github.com/scaleway/scaleway-sdk-go/blob/master/api/instance/v1/instance_metadata_sdk.go
	"169.254.42.42/32", "fd00:42::42/128",
	// Volcengine. github.com/volcengine/volcengine-go-sdk/blob/master/docs/1-Credentials-zh.md
	"100.96.0.96/32",
	// UCloud. github.com/ucloud/ucloud-sdk-go/blob/master/ucloud/metadata/client.go
	"100.80.80.80/32",
	// Google. docs.cloud.google.com/compute/docs/metadata/querying-metadata
	"fd20:ce::254/128",
)

// never are addresses no list can allow, except for metadata in them:
// link-local, what is no single host, and spellings of IPv4 addresses
// that a check of IPv4 rules would miss (NAT64 for local use, Teredo,
// 6to4, SIIT, IPv4-compatible).
var never = ipranges.Parse(
	"0.0.0.0/8", "169.254.0.0/16", "224.0.0.0/4", "240.0.0.0/4",
	"::/96", "::ffff:0:0:0/96", "64:ff9b:1::/48", "2001::/32", "2002::/16",
	"fe80::/10", "fec0::/10", "ff00::/8",
)

// IsMetadata reports whether ip, in any spelling, is a cloud metadata
// service.
func IsMetadata(ip netip.Addr) bool { return ipranges.Contain(metadata, ipranges.Plain(ip)) }

// isOwn reports whether ip is one of own, the addresses of the machine's
// interfaces.
func isOwn(ip netip.Addr, own []netip.Addr) bool {
	for _, o := range own {
		if ipranges.Plain(o) == ip {
			return true
		}
	}
	return false
}

// Grant is what a project allows for one target.
type Grant struct {
	// Networks are the allowed networks.
	Networks []netip.Prefix
	// Named: the name is allowed, whatever network it leads to, but not
	// to metadata.
	Named bool
	// ThisHost: the host itself is allowed.
	ThisHost bool
}

// Keeps reports whether g allows a connection that old allowed and that
// leads to ip. Which addresses are the host's own only the agent knows. So
// while nothing changed, the entry for the host covers any that can be one,
// and without that entry no connection that had it stays.
func (g Grant) Keeps(old Grant, ip netip.Addr) bool {
	if g.Named == old.Named && g.ThisHost == old.ThisHost && slices.Equal(g.Networks, old.Networks) {
		return g.allows(ip, nil) || g.allows(ip, []netip.Addr{ipranges.Plain(ip)})
	}
	return (g.ThisHost || !old.ThisHost) && g.allows(ip, nil)
}

// allows judges an address that is about to be dialed. Spellings of an
// IPv4 address are judged as that address.
func (g Grant) allows(ip netip.Addr, own []netip.Addr) bool {
	ip = ipranges.Plain(ip)
	isMetadata, inNetworks := IsMetadata(ip), ipranges.Contain(g.Networks, ip)
	switch {
	case !ip.IsValid():
		return false
	case ip.IsLoopback() || ip.IsUnspecified(): // some are in never
		return g.ThisHost
	case ipranges.Contain(never, ip) && !isMetadata:
		return false
	case isMetadata && !inNetworks: // also if the host itself has the address
		return false
	case isOwn(ip, own):
		return g.ThisHost
	}
	return g.Named || inNetworks
}
