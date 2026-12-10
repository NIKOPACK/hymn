// Package netpolicy classifies literal destinations for outbound URL policies.
package netpolicy

import (
	"net/netip"
	"strings"
)

var (
	alibabaMetadataIP   = netip.MustParseAddr("100.100.100.200")
	awsIPv6MetadataIP   = netip.MustParseAddr("fd00:ec2::254")
	reservedNetPrefixes = []netip.Prefix{
		netip.MustParsePrefix("100.64.0.0/10"),  // CGNAT / Tailscale / internal cloud VPCs
		netip.MustParsePrefix("192.0.0.0/24"),   // IETF protocol assignments
		netip.MustParsePrefix("198.18.0.0/15"),  // Benchmark / internal network testing
		netip.MustParsePrefix("240.0.0.0/4"),    // Reserved Class E
		netip.MustParsePrefix("64:ff9b::/96"),   // NAT64 well-known prefix
		netip.MustParsePrefix("64:ff9b:1::/48"), // NAT64 local-use prefix
		netip.MustParsePrefix("2002::/16"),      // 6to4 IPv6
		netip.MustParsePrefix("100::/64"),       // IPv6 discard prefix
	}
)

// IsRestrictedIP identifies addresses unsuitable for unrestricted external traffic.
func IsRestrictedIP(addr netip.Addr) bool {
	addr = addr.Unmap()
	if addr.Zone() != "" || !addr.IsGlobalUnicast() || addr.IsLoopback() || addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() || addr == alibabaMetadataIP || addr == awsIPv6MetadataIP {
		return true
	}
	for _, pfx := range reservedNetPrefixes {
		if pfx.Contains(addr) {
			return true
		}
	}
	return false
}

// IsAmbiguousIPv4 reports hostnames that URL consumers may interpret as a numeric address.
// Callers must first handle canonical IP literals with netip.ParseAddr.
func IsAmbiguousIPv4(host string) bool {
	labels := strings.Split(host, ".")
	if len(labels) == 0 {
		return true
	}
	last := labels[len(labels)-1]
	if isAllDigits(last) || isHexLabel(last) {
		return true
	}
	allNumeric := true
	for _, lbl := range labels {
		if isHexLabel(lbl) {
			return true
		}
		if len(lbl) > 1 && lbl[0] == '0' && isAllDigits(lbl) {
			return true
		}
		if !isAllDigits(lbl) {
			allNumeric = false
		}
	}
	return allNumeric
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isHexLabel(s string) bool {
	if !strings.HasPrefix(s, "0x") || len(s) <= 2 {
		return false
	}
	for i := 2; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
