package authz_test

import (
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// Every permission of the database is in the form for a role once.
func TestLevelsHaveEveryPermission(t *testing.T) {
	rows, err := storagetest.OpenDB(t).Permissions().List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, p := range rows {
		want = append(want, p.Slug)
	}
	slices.Sort(want)
	if got := authz.Permissions(); !slices.Equal(got, want) {
		t.Errorf("levels.go has\n%v\nthe database has\n%v", got, want)
	}
}
