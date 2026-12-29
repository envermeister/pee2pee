// Package machineid replaces github.com/denisbrodbeck/machineid, through the
// replace directive in pee2pee's go.mod.
//
// croc sends the machine ID to the other side of every transfer and has no
// option to leave it out. The real one never changes, so it would let people
// recognize the same device across transfers. croc shows an empty ID as
// "unknown" and works without it.
package machineid

// ID returns no machine ID.
func ID() (string, error) { return "", nil }

// ProtectedID returns no machine ID.
func ProtectedID(string) (string, error) { return "", nil }
