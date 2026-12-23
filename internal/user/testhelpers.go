package user

import "testing"

// SetPasswordHashCostForTest lowers PasswordHashCost for a test and restores
// it afterwards: the real cost makes a package with many logins slow, above
// all with -race. It is not in a _test.go file, as other packages use it.
func SetPasswordHashCostForTest(t testing.TB, cost int) {
	t.Helper()
	prev := PasswordHashCost
	PasswordHashCost = cost
	t.Cleanup(func() { PasswordHashCost = prev })
}
