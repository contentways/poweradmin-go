// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package instrumentation

import "strings"

// Only return literal templates. Even opaque record IDs, RRSet names and
// unknown future routes must never introduce user data into metric labels.
var metricRoutes = []string{
	"/zones", "/zones/{id}", "/zones/{id}/records", "/zones/{id}/records/bulk", "/zones/{id}/records/{record_id}",
	"/zones/{id}/rrsets", "/zones/{id}/rrsets/{name}/{type}",
	"/zones/{id}/dnssec", "/zones/{id}/dnssec/keys", "/zones/{id}/dnssec/keys/import", "/zones/{id}/dnssec/keys/{key_id}", "/zones/{id}/dnssec/rectify",
	"/zones/{id}/metadata", "/zones/{id}/metadata/{kind}", "/zones/{id}/owners", "/zones/{id}/owners/{user_id}",
	"/users", "/users/{id}", "/groups", "/groups/{id}", "/groups/{id}/members", "/groups/{id}/members/{user_id}",
	"/groups/{id}/zones", "/groups/{id}/zones/{zone_id}",
	"/zone-templates", "/zone-templates/{id}", "/zone-templates/{id}/records", "/zone-templates/{id}/records/{record_id}",
	"/permission-templates", "/permission-templates/{id}", "/permissions", "/permissions/{id}",
	"/zones/{id}/notify", "/zones/{id}/retrieve",
	"/audit/changes", "/api-keys", "/api-keys/{id}",
	"/capabilities", "/zones/{id}/change-requests", "/change-requests", "/change-requests/{id}",
	"/change-requests/{id}/approve", "/change-requests/{id}/reject",
	"/server/status", "/dynamic-dns",
}

func metricEndpoint(path string) string {
	path, _, _ = strings.Cut(path, "?")
	path = strings.TrimPrefix(path, "/")
	for _, route := range metricRoutes {
		if matchesRoute(route[1:], path) {
			return route
		}
	}
	return "unknown"
}

func matchesRoute(pattern, path string) bool {
	for {
		part, remainingPattern, moreParts := strings.Cut(pattern, "/")
		value, remainingPath, moreValues := strings.Cut(path, "/")
		if moreParts != moreValues || value == "" || (part[0] != '{' && value != part) {
			return false
		}
		if !moreParts {
			return true
		}
		pattern, path = remainingPattern, remainingPath
	}
}
