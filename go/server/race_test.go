//go:build race

package server

// raceEnabled is true under the race detector, which slows code down too
// unevenly for wall-clock limits.
const raceEnabled = true
