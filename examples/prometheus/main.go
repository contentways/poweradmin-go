// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0

// Command prometheus lists one page of zones and prints the client's metrics.
// Set POWERADMIN_URL and POWERADMIN_API_KEY before running it.
package main

import (
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"os"

	"github.com/contentways/poweradmin-go/v5/poweradmin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func main() {
	reg := prometheus.NewRegistry()
	client, err := poweradmin.NewClient(
		poweradmin.WithBaseURL(os.Getenv("POWERADMIN_URL")),
		poweradmin.WithAPIKey(os.Getenv("POWERADMIN_API_KEY")),
		poweradmin.WithInstrumentation(reg),
	)
	if err != nil {
		log.Fatal(err)
	}
	_, _, err = client.Zone.List(context.Background(), poweradmin.ListOpts{PerPage: 1})

	// Simulate a scrape without opening a listening port.
	handler := promhttp.HandlerFor(reg, promhttp.HandlerOpts{})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if _, writeErr := w.Body.WriteTo(os.Stdout); writeErr != nil {
		log.Fatal(writeErr)
	}
	if err != nil {
		log.Fatal(err)
	}
}
