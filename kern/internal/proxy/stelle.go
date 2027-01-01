package proxy

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	stelleDauer = 5 * 365 * 24 * time.Hour
	blattDauer  = 72 * time.Hour
	maxBlaetter = 1000
)

// stelle ist die eigene Zertifizierungsstelle. Schlüssel und Zertifikat liegen
// zusammen in einer Datei, damit sie nie auseinanderlaufen. Herausgegeben wird
// nur das Zertifikat.
type stelle struct {
	datei string
	jetzt func() time.Time

	mu         sync.Mutex
	schluessel *ecdsa.PrivateKey
	zert       *x509.Certificate
	blaetter   map[string]*blatt
}

type blatt struct {
	zert    *tls.Certificate
	bis     time.Time
	zuletzt time.Time
}

func (s *stelle) lade() error {
	roh, err := os.ReadFile(s.datei)
	if err != nil {
		return err
	}
	// Eine zurückgespielte Sicherung kann offenere Rechte mitbringen.
	if err := os.Chmod(s.datei, 0o600); err != nil {
		return err
	}
	var (
		schluessel *ecdsa.PrivateKey
		zert       *x509.Certificate
	)
	for {
		var b *pem.Block
		if b, roh = pem.Decode(roh); b == nil {
			break
		}
		switch b.Type {
		case "PRIVATE KEY":
			k, err := x509.ParsePKCS8PrivateKey(b.Bytes)
			if err != nil {
				return errors.New("Schlüssel beschädigt")
			}
			schluessel, _ = k.(*ecdsa.PrivateKey)
		case "CERTIFICATE":
			if zert, err = x509.ParseCertificate(b.Bytes); err != nil {
				return errors.New("Zertifikat beschädigt")
			}
		}
	}
	if schluessel == nil || zert == nil || !zert.IsCA || !schluessel.PublicKey.Equal(zert.PublicKey) {
		return errors.New("Datei unvollständig")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.schluessel, s.zert, s.blaetter = schluessel, zert, map[string]*blatt{}
	return nil
}

func (s *stelle) erneuere() error {
	schluessel, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	nummer, err := seriennummer()
	if err != nil {
		return err
	}
	jetzt := s.jetzt()
	vorlage := &x509.Certificate{
		SerialNumber: nummer,
		// Das Kürzel hilft, nach dem Erneuern das alte vom neuen zu unterscheiden.
		Subject:   pkix.Name{CommonName: fmt.Sprintf("Zeronado Webfilter %04X", new(big.Int).And(nummer, big.NewInt(0xffff))), Organization: []string{"Zeronado"}},
		NotBefore: jetzt.Add(-24 * time.Hour), NotAfter: jetzt.Add(stelleDauer),
		IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, vorlage, vorlage, &schluessel.PublicKey, schluessel)
	if err != nil {
		return err
	}
	zert, err := x509.ParseCertificate(der)
	if err != nil {
		return err
	}
	k, err := x509.MarshalPKCS8PrivateKey(schluessel)
	if err != nil {
		return err
	}
	var b bytes.Buffer
	_ = pem.Encode(&b, &pem.Block{Type: "PRIVATE KEY", Bytes: k})
	_ = pem.Encode(&b, &pem.Block{Type: "CERTIFICATE", Bytes: der})

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := schreibeGeheim(s.datei, b.Bytes()); err != nil {
		return err
	}
	s.schluessel, s.zert, s.blaetter = schluessel, zert, map[string]*blatt{}
	return nil
}

// schreibeGeheim ersetzt die Datei in einem Zug. CreateTemp legt mit 0600 an,
// der Schlüssel ist also zu keinem Zeitpunkt für andere lesbar.
func schreibeGeheim(datei string, inhalt []byte) error {
	f, err := os.CreateTemp(filepath.Dir(datei), filepath.Base(datei)+".neu*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(inhalt)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), datei)
}

func seriennummer() (*big.Int, error) {
	return rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
}

// zertifikat liefert das Blattzertifikat für genau einen Namen.
func (s *stelle) zertifikat(host string) (*tls.Certificate, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	jetzt := s.jetzt()
	if s.zert == nil {
		return nil, errors.New("keine Zertifizierungsstelle")
	}
	if b := s.blaetter[host]; b != nil && jetzt.Add(blattDauer/3).Before(b.bis) {
		b.zuletzt = jetzt
		return b.zert, nil
	}
	schluessel, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	nummer, err := seriennummer()
	if err != nil {
		return nil, err
	}
	bis := jetzt.Add(blattDauer)
	if bis.After(s.zert.NotAfter) {
		bis = s.zert.NotAfter
	}
	vorlage := &x509.Certificate{
		SerialNumber: nummer, Subject: pkix.Name{Organization: []string{"Zeronado"}},
		NotBefore: jetzt.Add(-time.Hour), NotAfter: bis, DNSNames: []string{host},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, vorlage, s.zert, &schluessel.PublicKey, s.schluessel)
	if err != nil {
		return nil, err
	}
	z := &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: schluessel}
	if len(s.blaetter) >= maxBlaetter {
		alt := ""
		for h, b := range s.blaetter {
			if alt == "" || b.zuletzt.Before(s.blaetter[alt].zuletzt) {
				alt = h
			}
		}
		delete(s.blaetter, alt)
	}
	s.blaetter[host] = &blatt{z, bis, jetzt}
	return z, nil
}

func (s *stelle) aktuell() *x509.Certificate {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.zert
}

func (s *stelle) da() bool { return s.aktuell() != nil }

func (s *stelle) gueltig() bool {
	z, jetzt := s.aktuell(), s.jetzt()
	return z != nil && jetzt.After(z.NotBefore) && jetzt.Before(z.NotAfter)
}

func (s *stelle) der() []byte {
	if z := s.aktuell(); z != nil {
		return bytes.Clone(z.Raw)
	}
	return nil
}

func (s *stelle) pem() []byte {
	if z := s.aktuell(); z != nil {
		return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: z.Raw})
	}
	return nil
}

func (s *stelle) auskunft() (fingerabdruck string, ablauf time.Time) {
	z := s.aktuell()
	if z == nil {
		return "", time.Time{}
	}
	summe := sha256.Sum256(z.Raw)
	return strings.ReplaceAll(fmt.Sprintf("% X", summe[:]), " ", ":"), z.NotAfter
}
