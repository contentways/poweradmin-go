// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package instrumentation

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

func TestRegister(t *testing.T) {
	var nilRegistry *prometheus.Registry
	for _, reg := range []prometheus.Registerer{nil, nilRegistry} {
		if _, err := Register(reg); err == nil {
			t.Fatal("expected invalid registerer to fail")
		}
	}
	reg := prometheus.NewPedanticRegistry()
	m, err := Register(reg)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Register(reg)
	if err != nil || m != again {
		t.Fatalf("expected shared collector, got %p and %p, err %v", m, again, err)
	}
	m.Retry("POST", "rate_limit")
	again.Retry("POST", "rate_limit")
	families, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, family := range families {
		if family.GetName() == "poweradmin_api_retries_total" && len(family.Metric) == 1 && family.Metric[0].Counter.GetValue() == 2 {
			return
		}
	}
	t.Fatalf("expected two retries in one series, got %v", families)
}

func TestRegistrationConflictIsAtomic(t *testing.T) {
	reg := prometheus.NewRegistry()
	reg.MustRegister(prometheus.NewGauge(prometheus.GaugeOpts{Name: "poweradmin_api_retries_total", Help: "conflict"}))
	if _, err := Register(reg); err == nil {
		t.Fatal("expected registration conflict")
	}
	families, err := reg.Gather()
	if err != nil || len(families) != 1 || families[0].GetName() != "poweradmin_api_retries_total" {
		t.Fatalf("unexpected collectors after conflict: %v, %v", families, err)
	}
}
