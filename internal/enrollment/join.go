package enrollment

import (
	"context"
	"fmt"
	"time"

	"github.com/WangYihang/Platypus/internal/joinkey"
	"github.com/WangYihang/Platypus/internal/storage"
)

// MintJoinKeyInput is a join key to make. The caller has checked all of it.
type MintJoinKeyInput struct {
	ProjectID    string
	IssuedByUser string
	Description  string
	TTL          time.Duration // 0: no end
	MaxUses      int           // 0: no limit
	// ServerKey goes into the key, and so does the endpoint of Join with InKey.
	ServerKey string
	Join      storage.JoinKey // without the door
}

// MintJoinKey makes an enrollment token that is a join key. Its text exists
// only in what is returned.
func (s *Service) MintJoinKey(ctx context.Context, in MintJoinKeyInput) (text string, t *storage.JoinToken, err error) {
	id, _, hash, full, err := generate(EnrollmentTokenPrefix)
	if err != nil {
		return "", nil, err
	}
	key := &joinkey.Key{ServerKey: in.ServerKey, Token: full, Addrs: in.Join.Addrs}
	if in.Join.InKey {
		key.Server = in.Join.ServerEndpoint
	}
	now := time.Now().UTC()
	t = &storage.JoinToken{
		EnrollmentToken: &storage.EnrollmentToken{
			TokenID: id, SecretHash: hash, ProjectID: in.ProjectID, IssuedByUser: in.IssuedByUser, IssuedAt: now,
			Description: in.Description, AutoApprove: true,
		},
		JoinKey: in.Join,
	}
	if in.TTL > 0 {
		end := now.Add(in.TTL)
		t.ExpiresAt = &end
	}
	if in.MaxUses > 0 {
		t.MaxUses = &in.MaxUses
	}
	t.Door = key.Door()
	text = key.Text()
	if _, err := joinkey.Parse(text); err != nil { // no host could use it
		return "", nil, fmt.Errorf("enrollment: join key: %w", err)
	}
	if err := s.db.EnrollmentTokens().CreateJoinKey(ctx, t); err != nil {
		return "", nil, fmt.Errorf("enrollment: create join key: %w", err)
	}
	return text, t, nil
}
