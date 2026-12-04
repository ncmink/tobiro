package sshtunnel

import "golang.org/x/sys/windows"

// net.Listen wraps Winsock errors, not the POSIX compatibility errnos.
const (
	bindAddrInUse    = windows.WSAEADDRINUSE
	bindAccessDenied = windows.WSAEACCES
)
