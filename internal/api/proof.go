package api

import (
	"encoding/json"

	"github.com/WangYihang/Platypus/internal/operations"
)

// proofBody says once more who calls: needed for a backup of the server and
// for a change to an administrator or to one's own second factor. For other
// people the header X-Platypus-Confirmation is enough (confirmation_required).
type proofBody struct {
	// AccountPassword is that of the caller.
	AccountPassword string `json:"account_password,omitempty"`
	// Code of the caller's second factor, or a recovery code, if they have one.
	Code string `json:"code,omitempty"`
	// Passkey is what the browser answered to the options of
	// /account/passkeys/confirm, in place of both.
	Passkey json.RawMessage `json:"passkey,omitempty" swaggertype:"object"`
}

func (p proofBody) proof() operations.Proof {
	return operations.Proof{AccountPassword: p.AccountPassword, Code: p.Code, Passkey: p.Passkey}
}

// unwrapDocument takes a document out of {"document": …, "account_password": …},
// as a document itself has no place for a password.
func unwrapDocument(body []byte) ([]byte, operations.Proof) {
	var wrapped struct {
		Document json.RawMessage `json:"document"`
		proofBody
	}
	if json.Unmarshal(body, &wrapped) != nil || wrapped.Document == nil {
		return body, operations.Proof{}
	}
	return wrapped.Document, wrapped.proof()
}
