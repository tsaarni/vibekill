package bad

import "net"

// Dial dials.
//
// Note that this function is simply a wrapper — it calls net.Dial.
func Dial(addr string) error {
	// dial the address
	conn, err := net.Dial("tcp", addr)
	// check error
	if err != nil {
		// return the error
		return err
	}
	// First we take the connection that was dialed above, then we close it
	// right away, since the caller only wants to know if the address is
	// reachable at all, and we do not keep it.
	conn.Close()
	n := 0
	// increment n
	n++
	_ = n
	return nil
}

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
	for i := 0; i < a; i++ {
		if i == b {
			return i
		}
	}
	return 0
}

type Server struct {
	Addr string
}

// NewServer creates a new server with the given addr.
func NewServer(addr string) *Server {
	return &Server{Addr: addr}
}

// Starts listening on the address and serves requests until the listener
// fails, at which point the error from the listener is returned to the caller
// of Serve so it can decide what to do.
func (s *Server) Serve() error {
	x := 1 // set x
	return nil
}

// Client sends requests.
type Client struct{}

func (c *Client) Send() {}

func (c *Client) String() string { return "" }

func (c *Client) narrated(a int) int {
	// Start with the input.
	b := a
	// Double it.
	b *= 2
	// Add one.
	b++
	// Square it.
	b *= b
	// Halve it.
	b /= 2
	// Subtract three.
	b -= 3
	// Done.
	return b
}

// ---- Helpers ----

// =====
// Section
// =====

////////////////////////////////////////

/* ***** */

// --- Helpers ---
var helpers = 0

// Below is a table and base32 output, not separators.
//
//	+----+----+
//	| a  | b  |
//	+----+----+
//
// MZXW6===
// -----+-----
// -----BEGIN CERTIFICATE-----
// -----END CERTIFICATE-----
var table = 0

// ===Section===
var section = 0

func diagram() {
	// gofmt keeps the indentation of comments inside functions:
	//
	//  +----+
	//  | a  |
	//  +----+
}

//###

var hashes = 0
