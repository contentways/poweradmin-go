// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
)

// Feature is a stable API feature identifier. New identifiers are preserved
// even when this version of the SDK does not define a constant for them.
type Feature string

const (
	FeatureZoneFilterName  Feature = "zones.filter.name"
	FeatureRRSets          Feature = "rrsets"
	FeatureBulkRecords     Feature = "records.bulk"
	FeatureBulkDryRun      Feature = "records.bulk.dry_run"
	FeatureDNSSECKeys      Feature = "dnssec.keys"
	FeatureDNSSECKeyImport Feature = "dnssec.keys.import"
	FeatureServerStatus    Feature = "server.status"
)

// Capabilities describes the server's implementation and the current
// credential's eligibility at the time of the request.
type Capabilities struct {
	SchemaVersion int              `json:"schema_version"`
	Features      map[Feature]bool `json:"features"`
	Availability  map[Feature]bool `json:"availability"`
}

// Supports reports whether the server implements feature. Missing and
// false entries both mean unsupported. Use [Capabilities.Available] to
// check eligibility separately.
func (c *Capabilities) Supports(feature Feature) bool {
	return c != nil && c.Features[feature]
}

// Available reports eligibility for an implemented feature. The second
// result is false for unsupported features and when the server omitted
// availability. A known false result may reflect configuration, key scope
// or global permissions. The API does not identify which condition failed.
func (c *Capabilities) Available(feature Feature) (available, known bool) {
	if !c.Supports(feature) {
		return false, false
	}
	available, known = c.Availability[feature]
	return available, known
}

// CapabilitiesClient discovers features without contacting PowerDNS.
type CapabilitiesClient struct{ client *Client }

// Get requests a fresh capability snapshot for the current credential.
// Servers without this endpoint can return a 404 [APIError]. Discovery
// does not guarantee zone access, backend health or successful writes.
func (c *CapabilitiesClient) Get(ctx context.Context) (*Capabilities, *Response, error) {
	var data struct {
		SchemaVersion int             `json:"schema_version"`
		Features      json.RawMessage `json:"features"`
		Availability  json.RawMessage `json:"availability"`
	}
	resp, err := c.client.get(ctx, "capabilities", checkedResult{&data})
	if err != nil {
		return nil, resp, err
	}
	if resp.StatusCode != http.StatusOK || data.SchemaVersion < 1 {
		return nil, resp, errors.New("poweradmin: invalid capabilities response")
	}
	features, err := decodeFeatureFlags(data.Features)
	if err != nil {
		return nil, resp, err
	}
	availability, err := decodeFeatureFlags(data.Availability)
	if err != nil {
		return nil, resp, err
	}
	return &Capabilities{SchemaVersion: data.SchemaVersion, Features: features, Availability: availability}, resp, nil
}

// The envelope decoder has already validated the JSON syntax. Read the
// dynamic identifiers exactly as supplied and reject duplicate keys and
// non-boolean values, including null, which json.Unmarshal accepts as false.
func decodeFeatureFlags(raw json.RawMessage) (map[Feature]bool, error) {
	invalid := errors.New("poweradmin: invalid capability flags")
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, invalid
	}
	flags := make(map[Feature]bool)
	for dec.More() {
		key, err := dec.Token()
		name, ok := key.(string)
		if err != nil || !ok || name == "" {
			return nil, invalid
		}
		feature := Feature(name)
		if _, duplicate := flags[feature]; duplicate {
			return nil, invalid
		}
		value, err := dec.Token()
		flag, ok := value.(bool)
		if err != nil || !ok {
			return nil, invalid
		}
		flags[feature] = flag
	}
	return flags, nil
}
