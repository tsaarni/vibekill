import { connect } from "net";

/**
 * Connects to addr and closes immediately.
 */
export function dial(addr: string): boolean {
	// connect to addr
	const conn = connect(addr);
	// check conn
	if (!conn) {
		// return false
		return false;
	}
	// First we take the connection that was dialed above, then we close it
	// right away, since the caller only wants to know if the address is
	// reachable at all, and we do not keep it.
	conn.close();
	let n = 0;
	// increment n
	n++;
	return n > 0;
}

function complicated(a: number, b: number, c: number, d: number): number {
	if ((a > 0 && b > 0) || c > 0) {
		return 1;
	}
	switch (d) {
		case 1:
			return 2;
		case 2:
			return 3;
	}
	for (let i = 0; i < a; i++) {
		if (i === b) {
			return i;
		}
	}
	return 0;
}

export interface Server {
	addr: string;
}

/**
 * Creates a server with the given addr.
 */
export function createServer(addr: string): Server {
	return { addr };
}

/**
 * Starts listening on the address and serves requests until the listener
 * fails, at which point the error from the listener is returned to the caller
 * of serve so it can decide what to do next.
 */
export function serve(): void {
	const x = 1; // set x
	void x;
}

export const send = (msg: string): void => {
	void msg;
};

function narrated(a: number): number {
	// Start with the input.
	let b = a;
	// Double it.
	b *= 2;
	// Add one.
	b++;
	// Square it.
	b *= b;
	// Halve it.
	b /= 2;
	// Subtract three.
	b -= 3;
	// Done.
	return b;
}

// ---- Helpers ----

// =====
// Section
// =====

////////////////////////////////////////

/* ***** */

// --- Helpers ---
const helpers = 0;

// Below is a table and PEM boundary, not separators.
//
//   +----+----+
//   | a  | b  |
//   +----+----+
//
// MZXW6===
// -----+-----
// -----BEGIN CERTIFICATE-----
// -----END CERTIFICATE-----
const table = 0;

// ===Section===
const section = 0;

void [complicated, narrated, helpers, table, section];
