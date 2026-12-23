//go:build race

package storage_test

// raceSlowdown is what the race detector adds to a time limit: queries that
// may take 3 s took up to 5.4 with it on four cores.
const raceSlowdown = 5
