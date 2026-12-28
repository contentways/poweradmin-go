// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
//go:build goverter

package poweradmin

// While goverter loads the package, its generated implementation is excluded.
// Embed the contract so the generated wrappers still type-check on a clean build.
type schemaConverter struct{ converter }
