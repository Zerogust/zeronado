//go:build !linux

package ipv6

// Moeglich meldet, ob es die Prüfung auf diesem System gibt.
const Moeglich = false

func oeffneDraht(anschluss) (draht, error) {
	return nil, Fehler("Die Prüfung auf IPv6-Lücken gibt es nur auf Linux.")
}
