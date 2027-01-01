// Copyright (c) 2026 Contentways
// SPDX-License-Identifier: Apache-2.0

package schema

import (
	"encoding/json"
	"testing"
)

func TestZoneCreateRequestOwnerEncoding(t *testing.T) {
	tests := []struct {
		name string
		req  ZoneCreateRequest
		want string
	}{
		{"omitted", ZoneCreateRequest{Name: "a.com", Type: "MASTER"}, `{"name":"a.com","type":"MASTER"}`},
		{"explicit null", ZoneCreateRequest{Name: "a.com", Type: "MASTER", OwnerUserID: OwnerUserIDNull(), GroupIDs: []int{2}},
			`{"name":"a.com","type":"MASTER","owner_user_id":null,"group_ids":[2]}`},
		{"user id", ZoneCreateRequest{Name: "a.com", Type: "MASTER", OwnerUserID: OwnerUserIDValue(7)},
			`{"name":"a.com","type":"MASTER","owner_user_id":7}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(tt.req)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			if string(got) != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestBulkRecordOperationJSON(t *testing.T) {
	for _, tc := range []struct {
		op   BulkRecordOperation
		want string
	}{
		{BulkRecordOperation{Action: "update", ID: "42"}, `{"action":"update","id":"42"}`},
		{BulkRecordOperation{Action: "update", ID: "42", SetTTL: true, SetDisabled: true, SetPriority: true}, `{"action":"update","id":"42","ttl":0,"priority":0,"disabled":false}`},
		{BulkRecordOperation{Action: "create", TTL: 60, Priority: 1, Disabled: true}, `{"action":"create","ttl":60,"priority":1,"disabled":true}`},
	} {
		got, err := json.Marshal(tc.op)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != tc.want {
			t.Errorf("got %s, want %s", got, tc.want)
		}
	}
}

func TestBulkRecordOperationWithCommentJSON(t *testing.T) {
	op := BulkRecordOperation{Action: "update", ID: "42", SetDisabled: true}
	for _, tc := range []struct {
		comment *string
		want    string
	}{
		{nil, `{"action":"update","id":"42","disabled":false}`},
		{new(""), `{"action":"update","id":"42","disabled":false,"comment":""}`},
		{new("ops"), `{"action":"update","id":"42","disabled":false,"comment":"ops"}`},
	} {
		got, err := json.Marshal(BulkRecordOperationWithComment{BulkRecordOperation: op, Comment: tc.comment})
		if err != nil || string(got) != tc.want {
			t.Errorf("got %s, %v; want %s", got, err, tc.want)
		}
	}
}

func TestBulkRecordOperationWithOptionsJSON(t *testing.T) {
	op := BulkRecordOperation{Action: "create", Type: "AAAA", SetDisabled: true}
	for _, tc := range []struct {
		ptr  bool
		want string
	}{
		{false, `{"action":"create","type":"AAAA","disabled":false,"comment":"ops"}`},
		{true, `{"action":"create","type":"AAAA","disabled":false,"comment":"ops","create_ptr":true}`},
	} {
		got, err := json.Marshal(BulkRecordOperationWithOptions{BulkRecordOperation: op, Comment: new("ops"), CreatePTR: tc.ptr})
		if err != nil || string(got) != tc.want {
			t.Errorf("got %s, %v; want %s", got, err, tc.want)
		}
	}
}
