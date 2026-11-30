// fakecloudflared is a minimal cloudflared stand-in for Tobiro publish tests.
package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func main() {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "version" {
		fmt.Println("cloudflared version 2025.4.1 (built 2025-04-02)")
		return
	}
	if len(args) >= 3 && args[0] == "tunnel" && args[1] == "token" {
		fmt.Println("eyJhbGciOiJIUzI1NiJ9.fake.token.value")
		return
	}

	metrics, tokenFile := "", ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--metrics":
			if i+1 < len(args) {
				metrics = args[i+1]
				i++
			}
		case "--token-file":
			if i+1 < len(args) {
				tokenFile = args[i+1]
				i++
			}
		}
	}

	if tokenFile != "" {
		if _, err := os.Stat(tokenFile); err != nil {
			fmt.Fprintln(os.Stderr, "missing token file")
			os.Exit(2)
		}
	}

	if metrics != "" {
		mux := http.NewServeMux()
		mux.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("# fake metrics\n"))
		})
		addr := metrics
		if !strings.Contains(addr, "://") {
			ln, err := net.Listen("tcp", addr)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(2)
			}
			go func() { _ = http.Serve(ln, mux) }()
		}
	}

	time.Sleep(30 * time.Millisecond)
	fmt.Println("Registered tunnel connection connIndex=0")

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
}