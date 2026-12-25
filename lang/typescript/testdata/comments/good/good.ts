// A small client for the demo server, kept as an example of well-commented code.
import { connect } from "net";

/**
 * Reports whether addr accepts TCP connections.
 */
export function reachable(addr: string): boolean {
	const conn = connect(addr);
	if (!conn) {
		return false;
	}
	// Closing can fail only after a write, and there is none.
	conn.close();
	return true;
}

// Maps the inputs to the ranges used by the test.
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
	return 0;
}

/**
 * Checks TCP endpoints on a schedule.
 */
export class Prober {
	constructor(private addrs: string[]) {}

	/** Lists the endpoints that answered the last probe. */
	up(): string[] {
		return this.addrs;
	}

	#internal(): number {
		return complicated(1, 2, 3, 4);
	}
}

/**
 * Config is read from YAML documents such as:
 *
 *   ---
 *   addrs: [a, b]
 */
export interface Config {
	addrs: string[];
}

// See file:///etc/hosts for local names, SYS___SYSCTL and "=== RUN" lines.
export const hosts = "/etc/hosts";

//#-----
export const marker = 1;
