// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import "github.com/prometheus/client_golang/prometheus"

// WithInstrumentation records HTTP attempts in reg. Clients using the same
// registry share their metrics. Passing nil disables instrumentation.
// A typed nil registerer causes NewClient to return an error.
// The caller owns the registry and is responsible for exposing it.
func WithInstrumentation(reg prometheus.Registerer) Option {
	return func(c *Client) {
		c.registerer = reg
	}
}
