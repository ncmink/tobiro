// Package sshcore is the shared embedded SSH stack for Tobiro.
//
// SSH tunnels and SSH sessions both dial with golang.org/x/crypto/ssh in-process.
// Security policy, host-key verification, client configuration, and negotiation
// metadata live here; forwarding and interactive PTY lifecycle stay in their
// respective managers.
package sshcore