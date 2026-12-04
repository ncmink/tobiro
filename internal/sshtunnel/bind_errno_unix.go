//go:build !windows

package sshtunnel

import "syscall"

const (
	bindAddrInUse    = syscall.EADDRINUSE
	bindAccessDenied = syscall.EACCES
)
