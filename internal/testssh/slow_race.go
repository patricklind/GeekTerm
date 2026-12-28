//go:build race

package testssh

// Slow is how much longer work may take in tests that measure it. The race
// detector makes it 5 to 15 times slower.
const Slow = 15
