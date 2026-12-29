package operations

import (
	"context"
	"strings"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Signing a command line in for the terminals of its user, which go on without
// a browser (docs/design/terminal-cli.md). A person proves in the web UI that
// they are there: an access token, made for programs, gets no code. What the
// code gives is a session in all but its prefix, which only the operations with
// Spec.ForTerminals take.

// terminalCode is before the name in the data of a code for terminals. That of
// a token is JSON, so neither can be used as the other, by an older replica
// neither.
const terminalCode = "terminals:"

// confirmedBy is between the name and how the user confirmed who they are.
const confirmedBy = "\n"

// signedInByCode is how a command line signs in.
const signedInByCode = "command_line_code"

// TerminalCodeRequest asks for a code for the command line called Name.
type TerminalCodeRequest struct{ Name string }

func (*TerminalCodeRequest) scope() Scope { return Scope{} }

func (s *Service) registerTerminalSignIn() {
	audit := func() *AuditSpec { return authAudit("user.terminal_sign_in") }
	refusals := audit()
	refusals.FailuresOnly = true // the exchange records the sign-in
	s.IssueTerminalCode = define(s, Spec{
		Name: "issue_terminal_code", Action: authz.ChangeAccount, Reach: ReachNoHosts, SideEffect: Additive, Audit: refusals,
	}, s.issueTerminalCode)
	s.ExchangeTerminalCode = define(s, Spec{
		Name: "exchange_terminal_code", Action: authz.Public, Reach: ReachNoHosts, SideEffect: Additive, Audit: audit(),
	}, s.exchangeTerminalCode)
}

func (s *Service) issueTerminalCode(ctx context.Context, c *Call, req *TerminalCodeRequest) (*NewCLICode, error) {
	if s.codes == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "signing in with a code is not configured")
	}
	if req.Name == "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "name required")
	}
	if err := tokenNameFits(req.Name); err != nil {
		return nil, err
	}
	if err := s.confirmForTokens(ctx, c); err != nil {
		return nil, err
	}
	// Behind the name, where an older replica takes it for a part of that.
	return s.newCode(c, terminalCode+req.Name+confirmedBy+c.confirmedWith)
}

func (s *Service) exchangeTerminalCode(ctx context.Context, c *Call, req *ExchangeCLICodeRequest) (*NewSession, error) {
	var name string
	owner, err := s.redeemCode(ctx, c, req.Code, func(data string) (ok bool) {
		name, ok = strings.CutPrefix(data, terminalCode)
		return ok
	})
	if err != nil {
		return nil, err
	}
	c.setTarget("user", owner.UserID, owner.Username)
	if i := strings.LastIndex(name, confirmedBy); i >= 0 { // not in a code of an older replica
		c.setMeta("confirmed_with", name[i+len(confirmedBy):])
		name = name[:i]
	}
	c.setMeta("name", name)
	u, err := s.db.Users().GetByID(ctx, owner.UserID)
	if err != nil {
		return nil, userLookup(err, "lookup user")
	}
	out, err := s.storeSession(ctx, c, u, optoken.TerminalsPrefix, storage.UserSession{Name: name, GivenBy: owner.TokenID}, nil)
	if err == nil {
		s.tellNewNetwork(ctx, c, u, signedInByCode)
	}
	return out, err
}
