package main

import (
	"os"
	"syscall"
)

const kannNeuStarten = true

// starteNeu ersetzt den laufenden Prozess durch sich selbst. Das klappt mit und
// ohne systemd und auch in einem Container.
func starteNeu() error {
	p, err := os.Executable()
	if err != nil {
		return err
	}
	return syscall.Exec(p, os.Args, os.Environ())
}
