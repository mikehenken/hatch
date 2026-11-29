package main

import "golang.org/x/sys/unix"

type unixSysinfo = unix.Sysinfo_t

// /proc/meminfo may be restricted; sysinfo(2) is a syscall.
func sysinfo(si *unix.Sysinfo_t) error { return unix.Sysinfo(si) }

// MemNow returns total and available bytes.
func MemNow() (total, free uint64) {
	var si unix.Sysinfo_t
	if unix.Sysinfo(&si) != nil {
		return 0, 0
	}
	u := uint64(si.Unit)
	return si.Totalram * u, (si.Freeram + si.Bufferram) * u
}
