package operations

import (
	"context"
	"encoding/json"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Signing a command line in. The browser session chooses what the token may do
// and gets a code; whoever has the code gets the token within a minute, once.
// The token is made for that session, as if it had asked for it itself, so
// what issue_pat checks holds here too, both times.

// NewCLICode is a code just issued.
type NewCLICode struct {
	Code      string
	ExpiresAt time.Time
}

// ExchangeCLICodeRequest gives a code for its token.
type ExchangeCLICodeRequest struct {
	Code string
}

func (*ExchangeCLICodeRequest) scope() Scope { return Scope{} }

// CLISignIn is the token of a code, and whose it is.
type CLISignIn struct {
	NewPAT
	Username string
}

// cliCodeData is what a code is stored with.
type cliCodeData struct {
	IssuePATRequest
	// ConfirmedWith is for the activity row of the token.
	ConfirmedWith string `json:"confirmed_with,omitempty"`
}

func (s *Service) registerCLICodes() {
	refusals := patAudit("pat.issue")
	refusals.FailuresOnly = true // the exchange records the token
	s.IssueCLICode = define(s, Spec{
		Name: "issue_cli_code", Action: authz.ChangeAccount, Reach: ReachNoHosts, SideEffect: Additive, Audit: refusals,
	}, s.issueCLICode)
	// The code is the credential. It stands for the session that asked for it.
	s.ExchangeCLICode = define(s, Spec{
		Name: "exchange_cli_code", Action: authz.Public, Reach: ReachNoHosts, SideEffect: Additive, Audit: patAudit("pat.issue"),
	}, s.exchangeCLICode)
	s.registerTerminalSignIn()
}

func (s *Service) issueCLICode(ctx context.Context, c *Call, req *IssuePATRequest) (*NewCLICode, error) {
	if s.codes == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "signing in with a code is not configured")
	}
	if req.Document != nil { // it would not be in the stored code, nor its limits
		return nil, Errorf(apierror.CodeInvalidArgument, "a code cannot be for a document")
	}
	if _, _, err := s.newPAT(ctx, c, req); err != nil {
		return nil, err
	}
	if err := s.confirmForTokens(ctx, c); err != nil {
		return nil, err
	}
	wanted, err := json.Marshal(cliCodeData{IssuePATRequest: *req, ConfirmedWith: c.confirmedWith})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "encode the token", Err: err}
	}
	return s.newCode(c, string(wanted))
}

// newCode is a code of the session of c, for what data says.
func (s *Service) newCode(c *Call, data string) (*NewCLICode, error) {
	session := &authn.Principal{Kind: authn.PrincipalUser, UserID: c.Caller.UserID, TokenID: c.Caller.TokenID}
	expires := time.Now().UTC().Add(authn.TicketTTL)
	code, err := s.codes.IssueCode(session, data)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store the code", Err: err}
	}
	return &NewCLICode{Code: code, ExpiresAt: expires}, nil
}

func (s *Service) exchangeCLICode(ctx context.Context, c *Call, req *ExchangeCLICodeRequest) (*CLISignIn, error) {
	var wanted cliCodeData
	owner, err := s.redeemCode(ctx, c, req.Code, func(data string) bool { return json.Unmarshal([]byte(data), &wanted) == nil })
	if err != nil {
		return nil, err
	}
	c.setMeta("with", "code")
	if wanted.ConfirmedWith != "" { // else the code is of an older replica
		c.setMeta("confirmed_with", wanted.ConfirmedWith)
	}
	pat, ttl, err := s.newPAT(ctx, c, &wanted.IssuePATRequest)
	if err != nil {
		return nil, err
	}
	made, err := s.storePAT(ctx, c, &wanted.IssuePATRequest, pat, ttl)
	if err != nil {
		return nil, err
	}
	return &CLISignIn{NewPAT: *made, Username: owner.Username}, nil
}

// redeemCode has c go on as the session that asked for the code, if that may
// still change the account. wanted reads what the code is for, and is false for
// a code of another kind.
func (s *Service) redeemCode(ctx context.Context, c *Call, code string, wanted func(data string) bool) (*authz.Principal, error) {
	if s.codes == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "signing in with a code is not configured")
	}
	// By address, as a wrong code names no user.
	end, retryAfter := beginAttempt(ctx, s.passwordThrottle, c.Caller.IP, "code from "+c.Caller.IP)
	if end == nil {
		s.refusedByAddress(c, "rate limit exceeded")
		return nil, &Error{Kind: apierror.CodeRateLimited, Msg: "too many wrong codes — wait a moment and try again", RetryAfter: retryAfter}
	}
	defer end(LoginUnchecked)
	session, data, ok := s.codes.ConsumeCode(code)
	if !ok || session == nil || !wanted(data) {
		end(LoginFailed)
		c.setOutcome(storage.OutcomeDenied, "wrong code")
		return nil, errWrongCode()
	}
	end(LoginSucceeded)
	owner := &authz.Principal{UserID: session.UserID, TokenID: session.TokenID}
	if s.refresh != nil {
		var err error
		if owner, err = s.refresh(ctx, owner, c.Caller.IP); err != nil {
			return nil, fromAuthz(err)
		}
	}
	c.Caller.Principal = *owner
	if _, err := s.authz.Authorize(ctx, owner, authz.ChangeAccount, authz.Resource{}); err != nil {
		return nil, fromAuthz(err)
	}
	return owner, nil
}

func errWrongCode() error {
	return Errorf(apierror.CodeUnauthenticated, "the code is wrong, too old or was used before")
}
