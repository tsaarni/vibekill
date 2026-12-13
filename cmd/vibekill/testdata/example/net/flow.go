// Flows between two addresses.

package net

import "net/netip"

// Flow returns the key of the flow from src.
func Flow(src []byte, port uint16) netip.AddrPort {
	// Parse the source.
	addr, ok := netip.AddrFromSlice(src)
	if !ok {
		// We return the zero value here because a malformed source address cannot belong to any flow that the caller could look up later on in the table of open flows.
		return netip.AddrPort{}
	}
	// We unmap the address here because IPv4 addresses can arrive in the IPv6 mapped form and the comparison later would fail otherwise for them in the lookup table.
	addr = addr.Unmap()
	// Both values are combined into one value so that the rest of the flow handling code only needs to pass around a single comparable key around.
	return netip.AddrPortFrom(addr, port)
}

func Use2(b []byte) { Flow(b, 2) }
