package operations

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/forward"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Whether hosts reach one address and port (#606,
// docs/design/reachability.md): a bulk task of kind "connect_check", for one
// host as well.

const bulkKindConnect = "connect_check"

// maxCertificateNames is how many names of a certificate are kept.
const maxCertificateNames = 20

// BulkConnectRequest asks every agent for a connection to one address and
// port.
type BulkConnectRequest struct {
	BulkRequest
	connectTask
	RetryOf string `json:"-"`
}

// connectTask is the stored request.
type connectTask struct {
	Address string `json:"address"`
	Port    int    `json:"port"`
	TLS     bool   `json:"tls,omitempty"`
}

func (t *connectTask) title() string {
	title := net.JoinHostPort(t.Address, strconv.Itoa(t.Port))
	if t.TLS {
		title += " (TLS)"
	}
	return title
}

// ConnectionCheck is what a host found when it connected. All texts come
// from the host, its DNS server and the service.
type ConnectionCheck struct {
	// LookupError is why the name led to no address.
	LookupError  string `json:"lookup_error,omitempty" enums:"name_not_found,name_lookup_failed"`
	LookupDetail string `json:"lookup_detail,omitempty"`
	// Time to look the name up, 0 for an IP address.
	LookupMs uint32 `json:"lookup_ms"`
	// What the name leads to, each address with its result.
	Addresses []CheckedAddress `json:"addresses"`
	// Addresses of the name that were not tried because there are too many.
	MoreAddresses uint32 `json:"more_addresses,omitempty"`
	// Only when TLS was asked for and a port is open.
	TLS *CheckedTLS `json:"tls,omitempty"`
}

// CheckedAddress is one address and whether it was reached.
type CheckedAddress struct {
	Address string `json:"address"`
	Result  string `json:"result" enums:"open,connection_refused,timeout,unreachable"`
	// What the operating system says to unreachable.
	Detail string `json:"detail,omitempty"`
	Ms     uint32 `json:"ms"`
}

// CheckedTLS is how a TLS handshake went.
type CheckedTLS struct {
	Address string `json:"address"`
	// Absent when the handshake was done.
	Error   string `json:"error,omitempty" enums:"not_tls,closed,timeout,failed"`
	Detail  string `json:"detail,omitempty"`
	Version string `json:"version,omitempty"`
	Ms      uint32 `json:"ms"`
	// Can be there although the handshake failed.
	Certificate *CheckedCertificate `json:"certificate,omitempty"`
}

// CheckedCertificate is the certificate a service showed.
type CheckedCertificate struct {
	Subject string `json:"subject"`
	Issuer  string `json:"issuer"`
	// The names and addresses it is for, at most 20.
	Names         []string `json:"names,omitempty"`
	MoreNames     int      `json:"more_names,omitempty"`
	NotBeforeUnix int64    `json:"not_before_unix"`
	NotAfterUnix  int64    `json:"not_after_unix"`
	// By the clock and the certificate authorities of the host.
	Problems []string `json:"problems,omitempty" enums:"expired,not_yet_valid,wrong_name,untrusted"`
}

func connectBulkKind(links *core.AgentLinkService) bulkKind {
	return bulkKind{
		action: authz.HostsExec, hostUser: HostUserReport, category: storage.CategoryCommand,
		prepare: func(_ context.Context, task *storage.BulkTask, _ string) (*bulkWork, error) {
			var t connectTask
			if err := json.Unmarshal([]byte(task.Request), &t); err != nil {
				return nil, errors.New("bad connection request")
			}
			return &bulkWork{
				timeout: forward.MaxCheckTime + execReplyGrace,
				run: func(ctx context.Context, h *storage.Host, as authz.HostUser, _ func(string)) bulkOutcome {
					if !plugincompat.Resolve(h.AgentSupport).HasFeature(plugincompat.FeatureConnectCheck) {
						return bulkOutcome{state: storage.BulkFailed, code: string(apierror.CodeNeedsAgentUpgrade), err: "the agent on this host is too old for this check: upgrade the agent"}
					}
					resp, err := core.CallAgentRPC(ctx, links, as, h.AgentID, &v2pb.RpcRequest{
						Payload: &v2pb.RpcRequest_ConnectCheck{ConnectCheck: &v2pb.ConnectCheckRequest{Host: t.Address, Port: uint32(t.Port), Tls: t.TLS}},
					})
					return connectOutcome(h.AgentID, resp, err)
				},
			}, nil
		},
	}
}

// connectOutcome is what one host's answer means: it succeeded if an
// application could use the connection.
func connectOutcome(agentID string, resp *v2pb.RpcResponse, err error) bulkOutcome {
	if err != nil || resp == nil {
		return callFailed(agentID, err)
	}
	got := resp.GetConnectCheck()
	if msg := resp.GetError() + got.GetError(); msg != "" || got == nil {
		return bulkOutcome{state: storage.BulkFailed, code: bulkCodeAgentError, err: msg}
	}
	CleanReported(got)
	check := connectionCheck(got)
	raw, err := json.Marshal(check)
	if err != nil {
		return bulkOutcome{state: storage.BulkFailed, code: bulkCodeAgentError, err: "the answer could not be stored"}
	}
	out := bulkOutcome{state: storage.BulkSucceeded, result: string(raw)}
	if out.code, out.err = check.problem(); out.code != "" {
		out.state = storage.BulkFailed
	}
	return out
}

// problem is what keeps an application from using the connection, as a code
// and in words; empty when nothing does.
func (c *ConnectionCheck) problem() (code, words string) {
	if c.LookupError != "" {
		return c.LookupError, "the name leads to no address"
	}
	has := func(result string) bool {
		return slices.ContainsFunc(c.Addresses, func(a CheckedAddress) bool { return a.Result == result })
	}
	switch {
	case has(forward.CheckOpen):
	// The most telling one: a machine that refuses is there.
	case has(forward.CodeConnectionRefused):
		return forward.CodeConnectionRefused, "the port refuses connections"
	case has(forward.CodeTimeout):
		return forward.CodeTimeout, "no answer"
	default:
		return forward.CodeUnreachable, "no way to the address"
	}
	switch {
	case c.TLS == nil:
		return "", ""
	case c.TLS.Error != "":
		return "tls_failed", "the port is open, but TLS failed: " + c.TLS.Error
	case c.TLS.Certificate != nil && len(c.TLS.Certificate.Problems) > 0:
		return "certificate", "the port is open, but the certificate is not valid here: " + strings.Join(c.TLS.Certificate.Problems, ", ")
	}
	return "", ""
}

func connectionCheck(r *v2pb.ConnectCheckResponse) *ConnectionCheck {
	out := &ConnectionCheck{
		LookupError: clip(r.GetLookupError()), LookupDetail: clip(r.GetLookupDetail()), LookupMs: r.GetLookupMs(),
		Addresses: []CheckedAddress{}, MoreAddresses: r.GetMoreAddresses(),
	}
	for _, a := range r.GetAddresses()[:min(len(r.GetAddresses()), forward.MaxCheckAddresses)] {
		out.Addresses = append(out.Addresses, CheckedAddress{Address: clip(a.GetAddress()), Result: clip(a.GetResult()), Detail: clip(a.GetDetail()), Ms: a.GetMs()})
	}
	if t := r.GetTls(); t != nil {
		out.TLS = &CheckedTLS{Address: clip(t.GetAddress()), Error: clip(t.GetError()), Detail: clip(t.GetDetail()), Version: clip(t.GetVersion()), Ms: t.GetMs()}
		if c := t.GetCertificate(); c != nil {
			out.TLS.Certificate = checkedCertificate(c)
		}
	}
	return out
}

func checkedCertificate(c *v2pb.ConnectCheckCertificate) *CheckedCertificate {
	out := &CheckedCertificate{Subject: clip(c.GetSubject()), Issuer: clip(c.GetIssuer()), NotBeforeUnix: c.GetNotBeforeUnix(), NotAfterUnix: c.GetNotAfterUnix()}
	names := c.GetNames()
	out.MoreNames = max(0, len(names)-maxCertificateNames)
	for _, n := range names[:len(names)-out.MoreNames] {
		out.Names = append(out.Names, clip(n))
	}
	for _, p := range c.GetProblems()[:min(len(c.GetProblems()), 4)] {
		out.Problems = append(out.Problems, clip(p))
	}
	return out
}

// clip bounds a text that a host reported.
func clip(s string) string { return string(clipUTF8([]byte(s), 300)) }

// connectionOf is the stored answer of a host, nil without one.
func connectionOf(h *storage.BulkTaskHost) *ConnectionCheck {
	var c ConnectionCheck
	if h.Result == "" || json.Unmarshal([]byte(h.Result), &c) != nil {
		return nil
	}
	return &c
}

// bulkConnect stores the check and starts it; it does not wait.
func (s *Service) bulkConnect(ctx context.Context, c *Call, req *BulkConnectRequest) (*BulkTaskView, error) {
	if err := needAgents(c, &req.BulkRequest); err != nil {
		return nil, err
	}
	address, err := forward.NormalHost(req.Address)
	if err != nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "address must be one name or one IP address: %s", err)
	}
	if req.Port < 1 || req.Port > 65535 {
		return nil, Errorf(apierror.CodeInvalidArgument, "port must be from 1 to 65535")
	}
	task := connectTask{Address: address, Port: req.Port, TLS: req.TLS}
	c.setMeta("target", task.title())
	c.setMeta("agents", len(req.Agents))
	if s.links == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "agent links not configured")
	}
	request, err := json.Marshal(task)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store bulk task", Err: err}
	}
	t, err := s.createBulkTask(ctx, c, &req.BulkRequest, &storage.BulkTask{
		Kind: bulkKindConnect, Title: task.title(), Request: string(request), RetryOf: req.RetryOf,
	}, "", taskHosts(c.Hosts))
	if err != nil {
		return nil, err
	}
	v := s.bulkTaskView(ctx, t, map[string]string{})
	s.bulk.start(ctx, t.ID, nil)
	return &v, nil
}

func (s *Service) retryBulkConnect(ctx context.Context, caller *Caller, t *storage.BulkTask, agents []string) (*BulkTaskView, error) {
	req := &BulkConnectRequest{
		BulkRequest: BulkRequest{Project: t.ProjectID, Agents: agents, MaxConcurrency: t.MaxConcurrency, Selector: t.Selector},
		RetryOf:     t.ID,
	}
	if t.Request == "" || json.Unmarshal([]byte(t.Request), &req.connectTask) != nil {
		return nil, Errorf(apierror.CodeConflict, "the stored request cannot be read; send it again")
	}
	return s.BulkConnect.Do(ctx, caller, req)
}
