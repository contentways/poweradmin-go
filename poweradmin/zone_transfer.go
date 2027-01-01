// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

// Notify asks PowerDNS to send NOTIFY to a primary or producer zone's
// secondaries. HTTP 202 confirms acceptance. Delivery happens asynchronously.
// The caller needs zone view and settings edit permissions and an API key
// permitting updates when using key authentication.
func (z *ZoneClient) Notify(ctx context.Context, zoneID int) (*Response, error) {
	return z.transfer(ctx, fmt.Sprintf("zones/%d/notify", zoneID), zoneID)
}

// Retrieve asks PowerDNS to refresh a secondary zone from its configured
// primary. HTTP 202 confirms acceptance. The transfer happens asynchronously.
// Permissions are the same as for [ZoneClient.Notify].
func (z *ZoneClient) Retrieve(ctx context.Context, zoneID int) (*Response, error) {
	return z.transfer(ctx, fmt.Sprintf("zones/%d/retrieve", zoneID), zoneID)
}

func (z *ZoneClient) transfer(ctx context.Context, path string, zoneID int) (*Response, error) {
	if zoneID <= 0 {
		return nil, errors.New("poweradmin: zone transfer requires a positive zone ID")
	}
	// A transfer may already be queued if the response is lost.
	c := z.client.withoutReplay()
	var result struct {
		ZoneID int `json:"zone_id"`
	}
	resp, err := c.post(ctx, path, nil, strictResult{&result})
	if err != nil {
		return resp, err
	}
	if resp.StatusCode != http.StatusAccepted || result.ZoneID != zoneID {
		return resp, fmt.Errorf("poweradmin: expected HTTP 202 and zone ID %d for transfer, got HTTP %d and zone ID %d", zoneID, resp.StatusCode, result.ZoneID)
	}
	return resp, nil
}
