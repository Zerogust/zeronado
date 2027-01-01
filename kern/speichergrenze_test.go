package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVerfuegbar(t *testing.T) {
	const mb = 1 << 20
	for name, f := range map[string]struct {
		dateien map[string]string
		soll    int64
	}{
		"unbekannt": {nil, 0},
		"Rechner":   {map[string]string{"proc/meminfo": "MemTotal:       4194304 kB\nMemFree: 1 kB\n", "sys/fs/cgroup/memory.max": "max\n"}, 4096 * mb},
		"Container": {map[string]string{"proc/meminfo": "MemTotal: 4194304 kB\n", "proc/self/cgroup": "0::/\n", "sys/fs/cgroup/memory.max": "1073741824\n"}, 1024 * mb},
		"Dienst in einer Gruppe": {map[string]string{"proc/meminfo": "MemTotal: 4194304 kB\n", "proc/self/cgroup": "0::/system.slice/dns.service\n",
			"sys/fs/cgroup/system.slice/memory.max": "536870912\n", "sys/fs/cgroup/system.slice/dns.service/memory.max": "max\n"}, 512 * mb},
		"altes System ohne Grenze": {map[string]string{"proc/meminfo": "MemTotal: 1048576 kB\n", "sys/fs/cgroup/memory/memory.limit_in_bytes": "9223372036854771712\n"}, 1024 * mb},
	} {
		o := t.TempDir()
		for p, x := range f.dateien {
			p = filepath.Join(o, p)
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(x), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if n := verfuegbar(o); n != f.soll {
			t.Errorf("%s: %d MB statt %d", name, n/mb, f.soll/mb)
		}
	}
	for da, soll := range map[int64]int64{0: 0, 256: 192, 512: 384, 1024: 512, 4096: 2048} {
		if g := speichergrenze(da * mb); g != soll*mb {
			t.Errorf("%d MB: %d statt %d", da, g/mb, soll)
		}
	}
}
