//go:build !unix

package sicherung

import "os"

// Hier nicht feststellbar.
func gleichePlatte(_, _ os.FileInfo) bool { return false }
