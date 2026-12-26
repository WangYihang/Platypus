package backup

import (
	"errors"
	"fmt"
)

// Problem says, for programs, why a backup cannot be restored.
type Problem string

// Problems.
const (
	ProblemPassword   Problem = "wrong_password"
	ProblemNotABackup Problem = "not_a_backup"
	ProblemDamaged    Problem = "damaged"
	ProblemNewer      Problem = "newer_version"
	// ProblemOtherEdition: the backup has tables that this program knows
	// nothing of.
	ProblemOtherEdition Problem = "other_edition"
	// ProblemOtherKey: the server cannot write the key of the backup to where it
	// has its own.
	ProblemOtherKey Problem = "other_key"
	ProblemNoKeys   Problem = "no_keys"
	ProblemPostgres Problem = "postgres"
	// ProblemEmpty: nobody could sign in.
	ProblemEmpty   Problem = "no_accounts"
	ProblemNoSpace Problem = "no_space"
	ProblemOther   Problem = "failed"
)

type refusal struct {
	problem Problem
	text    string
}

func (r *refusal) Error() string { return r.text }

func refuse(p Problem, format string, args ...any) error {
	return &refusal{p, fmt.Sprintf(format, args...)}
}

// ProblemOf is the Problem that err stands for.
func ProblemOf(err error) Problem {
	r, refused := errors.AsType[*refusal](err)
	switch {
	case refused:
		return r.problem
	case errors.Is(err, ErrPassword):
		return ProblemPassword
	case errors.Is(err, ErrIncomplete), errors.Is(err, ErrDamaged):
		return ProblemDamaged
	case isNoSpace(err):
		return ProblemNoSpace
	}
	return ProblemOther
}
