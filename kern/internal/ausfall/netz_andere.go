//go:build !linux

package ausfall

import "net/netip"

// Moeglich meldet, ob es die gemeinsame Adresse auf diesem System gibt.
const Moeglich = false

const nurLinux = Fehler("Eine gemeinsame Adresse gibt es nur auf Linux. Der Server arbeitet ohne sie normal weiter.")

func oeffneNetz(string, []netip.Addr) (netz, error) { return nil, nurLinux }

func rechte() error { return nurLinux }
