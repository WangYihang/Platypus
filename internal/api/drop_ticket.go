package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// dropTicketTTL is long, as a folder is uploaded one file after another.
const dropTicketTTL = 24 * time.Hour

// dropTicket lets one user upload files to one host as the user of the host whom
// the agent found at their terminal or desktop. The page passes it on and
// cannot make one. The role is asked again with each use.
type dropTicket struct {
	Project, Agent, User string // whose it is
	Origin               string // storage.OriginTerminal or OriginDesktop
	HostUser, Kind       string `json:",omitempty"`
	// Exact is the folder that the agent found for a terminal: no link may take
	// its place.
	Exact   string `json:",omitempty"`
	Expires int64
}

func (s *PreviewSigner) dropMAC(payload string) []byte {
	m := hmac.New(sha256.New, s.secret)
	m.Write([]byte("platypus-drop-ticket/v1\n" + payload))
	return m.Sum(nil)
}

func (s *PreviewSigner) signDrop(t dropTicket) (string, error) {
	t.Expires = s.now().Add(dropTicketTTL).Unix()
	b, err := json.Marshal(t)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(b)
	return payload + "." + base64.RawURLEncoding.EncodeToString(s.dropMAC(payload)), nil
}

// readDrop is the ticket in text if it is for this user and host.
func (s *PreviewSigner) readDrop(text, project, agent, user string) (*dropTicket, error) {
	var t dropTicket
	payload, sum, _ := strings.Cut(text, ".")
	given, err := base64.RawURLEncoding.DecodeString(sum)
	if err != nil || !hmac.Equal(given, s.dropMAC(payload)) {
		return nil, operations.Errorf(apierror.CodeInvalidArgument, "drop_ticket is not one of this server: drop the file again")
	}
	b, err := base64.RawURLEncoding.DecodeString(payload)
	if err == nil {
		err = json.Unmarshal(b, &t)
	}
	if err != nil || t.Project != project || t.Agent != agent || t.User != user || s.now().Unix() > t.Expires {
		return nil, operations.Errorf(apierror.CodeInvalidArgument, "drop_ticket is for something else, or too old: drop the file again")
	}
	return &t, nil
}

func (t *dropTicket) dropped(folder string) storage.Dropped {
	return storage.Dropped{Origin: t.Origin, HostUser: t.HostUser, HostUserKind: t.Kind, Exact: t.Exact != "" && t.Exact == folder}
}
