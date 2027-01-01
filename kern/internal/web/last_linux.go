package web

import (
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// rechenzeit ist, was der Dienst seit dem Start an Prozessorzeit verbraucht hat.
func rechenzeit() (time.Duration, bool) {
	var r syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &r) != nil {
		return 0, false
	}
	return time.Duration(r.Utime.Nano() + r.Stime.Nano()), true
}

// belegt ist der Arbeitsspeicher, den der Dienst wirklich benutzt.
func belegt() uint64 {
	b, err := os.ReadFile("/proc/self/statm")
	if f := strings.Fields(string(b)); err == nil && len(f) > 1 {
		n, _ := strconv.ParseUint(f[1], 10, 64)
		return n * uint64(os.Getpagesize())
	}
	return 0
}

func platz(ordner string) (frei, gesamt uint64) {
	var s syscall.Statfs_t
	if syscall.Statfs(ordner, &s) != nil {
		return 0, 0
	}
	return s.Bavail * uint64(s.Bsize), s.Blocks * uint64(s.Bsize)
}
