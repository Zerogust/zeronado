package main

import (
	"log"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
)

// begrenzeSpeicher sagt der Speicherverwaltung von Go, ab wann sie eher
// aufräumen als wachsen soll. Ohne Angabe kennt sie nur den eigenen Bestand und
// lässt ihn auch in einem kleinen Container auf das Doppelte anwachsen. Die
// Grenze ist weich: Was gebraucht wird, bekommt das Programm trotzdem.
func begrenzeSpeicher() {
	if os.Getenv("GOMEMLIMIT") != "" {
		return // Der Nutzer hat selbst entschieden.
	}
	if g := speichergrenze(verfuegbar("/")); g > 0 {
		debug.SetMemoryLimit(g)
		log.Printf("Speicher: räumt ab %d MB verstärkt auf", g>>20)
	}
}

// speichergrenze lässt die Hälfte für das System und andere Programme. Kleine
// Geräte brauchen einen größeren Teil, sonst räumt es dort nur noch auf.
func speichergrenze(da int64) int64 {
	return max(da/2, min(da/4*3, 512<<20))
}

// verfuegbar nennt den Speicher des Rechners oder die engere Grenze des
// Containers in Bytes. Ist nichts bekannt, wie unter Windows, kommt 0.
func verfuegbar(wurzel string) int64 {
	lies := func(p string) string {
		roh, _ := os.ReadFile(filepath.Join(wurzel, p))
		return string(roh)
	}
	da := int64(0)
	enger := func(n int64) {
		if n > 0 && (da == 0 || n < da) {
			da = n
		}
	}
	for z := range strings.Lines(lies("proc/meminfo")) {
		if f := strings.Fields(z); len(f) > 1 && f[0] == "MemTotal:" {
			kb, _ := strconv.ParseInt(f[1], 10, 64)
			enger(kb << 10)
		}
	}
	grenze := func(p string) {
		n, _ := strconv.ParseInt(strings.TrimSpace(lies(p)), 10, 64) // "max" ergibt 0
		enger(n)
	}
	// Auch die Gruppen darüber dürfen begrenzen.
	for z := range strings.Lines(lies("proc/self/cgroup")) {
		if g, ok := strings.CutPrefix(strings.TrimSpace(z), "0::"); ok {
			for g = path.Clean("/" + g); g != "/"; g = path.Dir(g) {
				grenze("sys/fs/cgroup" + g + "/memory.max")
			}
		}
	}
	grenze("sys/fs/cgroup/memory.max")
	grenze("sys/fs/cgroup/memory/memory.limit_in_bytes") // ältere Systeme
	return da
}
