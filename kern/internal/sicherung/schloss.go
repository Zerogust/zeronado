package sicherung

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"sync"

	"golang.org/x/crypto/argon2"
)

// Aufbau einer verschlüsselten Datei: Kopf, Salz, Nonce, AES-256-GCM. Das
// Salz ist jedes Mal neu und damit auch der Schlüssel. Andere Werte für
// Argon2id brauchen einen neuen Kopf.
const (
	kopf       = "dnsblocker-sicherung 1\n"
	salzLaenge = 16

	// Die zweite Empfehlung aus RFC 9106, für Geräte mit wenig Speicher.
	argonZeit     = 3
	argonSpeicher = 64 << 10 // KiB
	argonFaeden   = 4
)

// einzeln: Jede Ableitung belegt 64 MiB.
var einzeln sync.Mutex

func schloss(kennwort string, salz []byte) (cipher.AEAD, error) {
	einzeln.Lock()
	schluessel := argon2.IDKey([]byte(kennwort), salz, argonZeit, argonSpeicher, argonFaeden, 32)
	einzeln.Unlock()
	b, err := aes.NewCipher(schluessel)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

func verschluessle(roh []byte, kennwort string) ([]byte, error) {
	aus := append([]byte(kopf), make([]byte, salzLaenge)...)
	_, _ = rand.Read(aus[len(kopf):]) // scheitert nie, siehe crypto/rand
	g, err := schloss(kennwort, aus[len(kopf):])
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, g.NonceSize())
	_, _ = rand.Read(nonce)
	vorn := bytes.Clone(aus)
	return g.Seal(append(aus, nonce...), nonce, roh, vorn), nil
}

// Verschluesselt meldet, ob eine Datei zum Zurückspielen ein Kennwort braucht.
func Verschluesselt(roh []byte) bool { return bytes.HasPrefix(roh, []byte(kopf)) }

// Entschluessle öffnet eine verschlüsselte Sicherung.
func Entschluessle(roh []byte, kennwort string) ([]byte, error) {
	if !Verschluesselt(roh) {
		return nil, Fehler("Die Datei ist keine verschlüsselte Sicherung.")
	}
	falsch := Fehler("Das Kennwort stimmt nicht oder die Datei ist beschädigt.")
	const vorn = len(kopf) + salzLaenge
	if len(roh) < vorn || len(roh) > maxDatei {
		return nil, falsch
	}
	g, err := schloss(kennwort, roh[len(kopf):vorn])
	if err != nil {
		return nil, err
	}
	if len(roh) < vorn+g.NonceSize() {
		return nil, falsch
	}
	aus, err := g.Open(nil, roh[vorn:vorn+g.NonceSize()], roh[vorn+g.NonceSize():], roh[:vorn])
	if err != nil {
		return nil, falsch
	}
	return aus, nil
}
