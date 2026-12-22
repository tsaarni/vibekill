// Package good passes all checks.
package good

import "net"

// Reachable reports whether addr accepts TCP connections.
func Reachable(addr string) bool {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return false
	}
	// Closing can fail only after a write, and there is none.
	conn.Close()
	return true
}

// complicated maps the inputs to the ranges used by the test.
func complicated(a, b, c, d int) int {
	if a > 0 && b > 0 || c > 0 {
		return 1
	}
	switch d {
	case 1, 2:
		return 2
	case 3:
		return 3
	}
	return 0
}

// A Prober checks TCP endpoints on a schedule.
type Prober struct {
	addrs []string
}

// Up lists the endpoints that answered the last probe.
func (p *Prober) Up() []string { return p.addrs }

func (p *Prober) String() string { return "" }

func (p *Prober) Addrs() []string { return p.addrs }

// Config is read from YAML documents such as:
//
//	---
//	addrs: [a, b]
type Config struct{}

// See file:///etc/hosts for local names, SYS___SYSCTL and "=== RUN" lines.
var hosts = "/etc/hosts"

var retries = 3  // tries before the dial gives up
func DialAgain() {}
