// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"math"
	"net/netip"
	"strconv"
	"strings"
)

func validTTL(ttl int) bool           { return ttl >= 0 && ttl <= math.MaxInt32 }
func validPriority(priority int) bool { return priority >= 0 && priority <= math.MaxUint16 }

// Only normalize DNS presentation differences. Preserve TXT case, spaces
// inside quotes, escapes and individual strings in multi-string records.
func dnsContent(typ, content string) string {
	content = strings.TrimSpace(content)
	switch strings.ToUpper(strings.TrimSpace(typ)) {
	case "TXT":
		if len(content) >= 2 && content[0] == '"' && content[len(content)-1] == '"' {
			return content
		}
		return `"` + content + `"`
	case "A", "AAAA":
		if addr, err := netip.ParseAddr(content); err == nil {
			return addr.String()
		}
	case "CNAME", "NS", "MX", "KX", "PTR", "SRV", "AFSDB", "DNAME", "ALIAS":
		fields := strings.Fields(content)
		if len(fields) > 0 {
			last := len(fields) - 1
			if fields[last] != "." {
				fields[last] = strings.ToLower(strings.TrimSuffix(fields[last], "."))
			}
			return strings.Join(fields, " ")
		}
	}
	return content
}

func ownerName(name, zone string) string {
	name = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
	zone = strings.TrimSuffix(strings.ToLower(zone), ".")
	if name == "@" || name == "" {
		return zone
	}
	if name == zone || strings.HasSuffix(name, "."+zone) {
		return name
	}
	return name + "." + zone
}

// Poweradmin normalizes all-digit SQL IDs. Other IDs are opaque.
func normalizedRecordID(id string) string {
	if n, err := strconv.ParseUint(id, 10, 64); err == nil {
		return strconv.FormatUint(n, 10)
	}
	return id
}
