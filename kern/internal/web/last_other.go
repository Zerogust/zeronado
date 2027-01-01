//go:build !linux

package web

import "time"

func rechenzeit() (time.Duration, bool)  { return 0, false }
func belegt() uint64                     { return 0 }
func platz(string) (frei, gesamt uint64) { return 0, 0 }
