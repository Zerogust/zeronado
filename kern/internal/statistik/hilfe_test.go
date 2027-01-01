package statistik

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func (s *Statistik) datei(tb testing.TB) []byte {
	tb.Helper()
	roh, err := os.ReadFile(filepath.Join(s.ordner, time.Now().Format(datum)+".json"))
	if err != nil {
		tb.Fatal(err)
	}
	return roh
}
