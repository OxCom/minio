// Copyright (c) 2015-2026 MinIO, Inc.
//
// This file is part of MinIO Object Storage stack
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <http://www.gnu.org/licenses/>.

package audit

import (
	"net/http/httptest"
	"testing"
)

// TestToEntryRedactsCredentials: an audit entry keeps who called and what
// was signed, never a token, a signature, a session token or an SSE-C key
// (fork/notes/149-audit-credentials.md). The request itself is not changed.
func TestToEntryRedactsCredentials(t *testing.T) {
	const (
		nodeToken = "eyJhbGciOiJIUzUxMiJ9.eyJhY2Nlc3NLZXkiOiJyb290In0.c2lnbmF0dXJl"
		v4Auth    = "AWS4-HMAC-SHA256 Credential=AKIA/20261213/us-east-1/s3/aws4_request, SignedHeaders=host;x-amz-date, Signature=0123abcd"
	)
	cases := []struct {
		name       string
		target     string
		headers    map[string]string
		wantHeader map[string]string
		wantQuery  map[string]string
	}{
		{
			name:       "grid upgrade with the node token",
			target:     "/minio/grid/v1",
			headers:    map[string]string{"Authorization": "Bearer " + nodeToken, "X-Minio-Time": "1797139500000000000"},
			wantHeader: map[string]string{"Authorization": "Bearer *REDACTED*", "X-Minio-Time": "1797139500000000000"},
		},
		{
			name:    "signed S3 request with a session token and an SSE-C key",
			target:  "/bkt/obj",
			headers: map[string]string{"Authorization": v4Auth, "X-Amz-Security-Token": "session-token", "X-Amz-Server-Side-Encryption-Customer-Key": "MzJieXRlc2tleQ=="},
			wantHeader: map[string]string{
				"Authorization":                             "AWS4-HMAC-SHA256 Credential=AKIA/20261213/us-east-1/s3/aws4_request, SignedHeaders=host;x-amz-date, Signature=*REDACTED*",
				"X-Amz-Security-Token":                      "*REDACTED*",
				"X-Amz-Server-Side-Encryption-Customer-Key": "*REDACTED*",
			},
		},
		{
			name:   "presigned GET",
			target: "/bkt/obj?X-Amz-Credential=AKIA%2F20261213%2Fus-east-1%2Fs3%2Faws4_request&X-Amz-Expires=604800&X-Amz-Signature=abcdef&X-Amz-Security-Token=tok",
			wantQuery: map[string]string{
				"X-Amz-Credential":     "AKIA/20261213/us-east-1/s3/aws4_request",
				"X-Amz-Expires":        "604800",
				"X-Amz-Signature":      "*REDACTED*",
				"X-Amz-Security-Token": "*REDACTED*",
			},
		},
		{
			name:      "STS web identity in the query",
			target:    "/?Action=AssumeRoleWithWebIdentity&WebIdentityToken=" + nodeToken + "&WebIdentityAccessToken=ya29.live",
			wantQuery: map[string]string{"Action": "AssumeRoleWithWebIdentity", "WebIdentityToken": "*REDACTED*", "WebIdentityAccessToken": "*REDACTED*"},
		},
	}
	for _, tc := range cases {
		r := httptest.NewRequest("GET", tc.target, nil)
		for k, v := range tc.headers {
			r.Header.Set(k, v)
		}
		entry := ToEntry(httptest.NewRecorder(), r, nil, "deployment")
		for k, want := range tc.wantHeader {
			if got := entry.ReqHeader[k]; got != want {
				t.Errorf("%s: header %s = %q, want %q", tc.name, k, got, want)
			}
		}
		for k, want := range tc.wantQuery {
			if got := entry.ReqQuery[k]; got != want {
				t.Errorf("%s: query %s = %q, want %q", tc.name, k, got, want)
			}
		}
		for k, v := range tc.headers {
			if got := r.Header.Get(k); got != v {
				t.Errorf("%s: request header %s changed to %q", tc.name, k, got)
			}
		}
	}
}
