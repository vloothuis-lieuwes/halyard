//go:build race

package vectors

// raceEnabled is true under the race detector, which slows code down too
// unevenly for the scale vectors' timing.
const raceEnabled = true
