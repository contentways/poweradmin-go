// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0
package poweradmin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"

	"github.com/contentways/poweradmin-go/v5/poweradmin/schema"
)

// DNSSECKeyImportOpts configures the import of an existing ISC/BIND private
// key. PowerDNS determines the algorithm and size. Keys default to inactive.
type DNSSECKeyImportOpts struct {
	Type       DNSSECKeyType
	PrivateKey string `json:"-"`
	Active     bool
	// AllowInsecureLoopback permits HTTP only on a literal loopback IP for local tests.
	AllowInsecureLoopback bool `json:"-"`
}

// String omits private key material when logging options.
func (o DNSSECKeyImportOpts) String() string {
	return fmt.Sprintf("DNSSECKeyImportOpts{Type:%q, PrivateKey:[REDACTED], Active:%t}", o.Type, o.Active)
}

// GoString also redacts private key material for %#v.
func (o DNSSECKeyImportOpts) GoString() string { return o.String() }

// DNSSECKeyImportResult is the public key information returned by Poweradmin.
type DNSSECKeyImportResult struct {
	DNSSECKey
	// SEP indicates the secure entry point flag. Nil means it was not reported.
	SEP *bool
}

const maxISCKeyBytes = 16 * 1024

var (
	iscVersion   = regexp.MustCompile(`(?im)^Private-key-format:[ \t]*v1\.[0-9]+[ \t\r]*$`)
	iscAlgorithm = regexp.MustCompile(`(?im)^Algorithm:[ \t]*[0-9]+\b`)
)

func (o DNSSECKeyImportOpts) validate(zoneID int, baseURL string) error {
	if zoneID <= 0 {
		return errors.New("poweradmin: DNSSEC import requires a positive zone ID")
	}
	switch o.Type {
	case DNSSECKeyTypeCSK, DNSSECKeyTypeKSK, DNSSECKeyTypeZSK:
	default:
		return errors.New("poweradmin: DNSSEC import requires key type ksk, zsk or csk")
	}
	// Check the same basic file markers as Poweradmin. PowerDNS validates
	// the cryptographic material and determines the algorithm and size.
	key := strings.TrimSpace(o.PrivateKey)
	if len(o.PrivateKey) > maxISCKeyBytes {
		return errors.New("poweradmin: DNSSEC private key exceeds 16 KiB")
	}
	if !iscVersion.MatchString(key) || !iscAlgorithm.MatchString(key) {
		return errors.New("poweradmin: DNSSEC import requires an ISC/BIND private key")
	}
	endpoint, err := url.Parse(baseURL)
	if err != nil || endpoint.Hostname() == "" {
		return errors.New("poweradmin: invalid DNSSEC import endpoint")
	}
	if endpoint.Scheme == "https" {
		return nil
	}
	if endpoint.Scheme == "http" && o.AllowInsecureLoopback {
		if ip, err := netip.ParseAddr(endpoint.Hostname()); err == nil && ip.IsLoopback() {
			return nil
		}
	}
	return errors.New("poweradmin: DNSSEC key import requires HTTPS")
}

// Use fixed messages because servers, proxies or transports may echo the key.
func importError(err error) error {
	if api, ok := errors.AsType[*APIError](err); ok {
		msg := "DNSSEC key import failed"
		switch api.StatusCode {
		case http.StatusBadRequest:
			msg = "DNSSEC import rejected: check key format, algorithm and server settings"
		case http.StatusNotFound:
			msg = "DNSSEC import endpoint or zone not found"
		case http.StatusConflict:
			msg = "zone state does not allow DNSSEC key import"
		default:
			if reason := http.StatusText(api.StatusCode); api.StatusCode >= 300 && reason != "" {
				msg += ": " + reason
			}
		}
		return &APIError{StatusCode: api.StatusCode, Message: msg}
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return errors.New("poweradmin: DNSSEC key import failed")
}

// ImportKey imports an ISC/BIND private key into a zone. Use a trusted HTTPS
// endpoint. The SDK does not retry, follow redirects or expose server error bodies
// for this request. A successful response contains only public key metadata.
func (d *DNSSECClient) ImportKey(ctx context.Context, zoneID int, opts DNSSECKeyImportOpts) (*DNSSECKeyImportResult, *Response, error) {
	if err := opts.validate(zoneID, d.client.baseURL); err != nil {
		return nil, nil, err
	}

	// HTTP 307/308 can replay the request body at another URL. Restrict only
	// this call, without mutating the shared client or the caller's transport.
	c := *d.client
	hc := *c.httpClient
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.httpClient = &hc
	c.debugWriter = nil
	c.retry = nil // Never replay private material, even on HTTP 429.

	req := struct {
		Type       DNSSECKeyType `json:"type"`
		PrivateKey string        `json:"privatekey"`
		Active     bool          `json:"active,omitempty"`
	}{Type: opts.Type, PrivateKey: opts.PrivateKey, Active: opts.Active}
	var result struct {
		schema.DNSSECKey
		SEP *bool `json:"sep"`
	}
	resp, err := c.post(ctx, fmt.Sprintf("zones/%d/dnssec/keys/import", zoneID), req, &result)
	// net/http retains replayable POST bodies in Response.Request.GetBody.
	if resp != nil && resp.Request != nil {
		request := resp.Request.Clone(resp.Request.Context())
		request.GetBody = nil
		request.Body = nil
		request.Header = nil
		request.Trailer = nil
		if request.URL != nil {
			request.URL.User = nil
		}
		resp.Request = request
	}
	if err != nil {
		return nil, resp, importError(err)
	}
	if result.ID <= 0 {
		return nil, resp, errors.New("poweradmin: DNSSEC key import response missing key ID")
	}
	return &DNSSECKeyImportResult{DNSSECKey: DNSSECKeyFromSchema(result.DNSSECKey), SEP: result.SEP}, resp, nil
}
