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

package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	"github.com/minio/madmin-go/v3"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio/internal/logger"
	logtarget "github.com/minio/minio/internal/logger/target/http"
	xnet "github.com/minio/pkg/v3/net"
)

// TestObjectForceDelete: an object DELETE with x-minio-force-delete removes
// every version of the object and everything under "<object>/". It needs
// s3:ForceDeleteObject; s3:DeleteObject (even with s3:DeleteObjectVersion)
// is not enough, a deny of s3:ForceDeleteObject on a prefix holds, and a
// version ID with the header is refused (fork/notes/150-object-force-delete.md).
func (s *TestSuiteIAM) TestObjectForceDelete(c *check) {
	ctx, cancel := context.WithTimeout(context.Background(), testDefaultTimeout)
	defer cancel()

	bucket := getRandomBucketName()
	if err := s.client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}); err != nil {
		c.Fatalf("bucket create error: %v", err)
	}
	if err := s.client.EnableVersioning(ctx, bucket); err != nil {
		c.Fatalf("enable versioning: %v", err)
	}
	put := func(object string) {
		c.Helper()
		if _, err := s.client.PutObject(ctx, bucket, object, bytes.NewReader([]byte(object)), int64(len(object)), minio.PutObjectOptions{}); err != nil {
			c.Fatalf("put %s: %v", object, err)
		}
	}
	// versions counts what root sees under prefix, every version and
	// delete marker included.
	versions := func(prefix string) int {
		c.Helper()
		n := 0
		for oi := range s.client.ListObjects(ctx, bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true, WithVersions: true}) {
			if oi.Err != nil {
				c.Fatalf("list %s: %v", prefix, oi.Err)
			}
			n++
		}
		return n
	}
	forceDelete := func(client *minio.Client, object, versionID string) string {
		c.Helper()
		err := client.RemoveObject(ctx, bucket, object, minio.RemoveObjectOptions{ForceDelete: true, VersionID: versionID})
		return minio.ToErrorResponse(err).Code
	}
	newUser := func(policyName, statements string) *minio.Client {
		c.Helper()
		doc := fmt.Appendf(nil, `{"Version":"2012-10-17","Statement":[%s]}`, strings.ReplaceAll(statements, "BUCKET", bucket))
		if err := s.adm.AddCannedPolicy(ctx, policyName, doc); err != nil {
			c.Fatalf("policy %s: %v", policyName, err)
		}
		accessKey, secretKey := mustGenerateCredentials(c)
		if err := s.adm.SetUser(ctx, accessKey, secretKey, madmin.AccountEnabled); err != nil {
			c.Fatalf("set user: %v", err)
		}
		if _, err := s.adm.AttachPolicy(ctx, madmin.PolicyAssociationReq{Policies: []string{policyName}, User: accessKey}); err != nil {
			c.Fatalf("attach %s: %v", policyName, err)
		}
		return s.getUserClient(c, accessKey, secretKey, "")
	}

	put("doc")
	put("doc")
	put("keep/a")
	put("keep/b")
	put("trail/a")

	// A user who may delete objects and versions, but not force-delete.
	deleter := newUser("fd-deleter", `
{"Effect":"Allow","Action":["s3:GetObject","s3:PutObject","s3:DeleteObject","s3:DeleteObjectVersion","s3:ListBucket","s3:ListBucketVersions"],
 "Resource":["arn:aws:s3:::BUCKET","arn:aws:s3:::BUCKET/*"]}`)
	if code := forceDelete(deleter, "doc", ""); code != "AccessDenied" {
		c.Fatalf("force-delete without s3:ForceDeleteObject: got %q, want AccessDenied", code)
	}
	if n := versions("doc"); n != 2 {
		c.Fatalf("doc after a refused force-delete: %d versions, want 2", n)
	}
	if code := forceDelete(deleter, "keep", ""); code != "AccessDenied" {
		c.Fatalf("force-delete of a prefix without s3:ForceDeleteObject: got %q, want AccessDenied", code)
	}

	// A user who may force-delete, except under keep.
	forcer := newUser("fd-forcer", `
{"Effect":"Allow","Action":["s3:GetObject","s3:PutObject","s3:DeleteObject","s3:ForceDeleteObject","s3:ListBucket"],
 "Resource":["arn:aws:s3:::BUCKET","arn:aws:s3:::BUCKET/*"]},
{"Effect":"Deny","Action":["s3:ForceDeleteObject"],"Resource":["arn:aws:s3:::BUCKET/keep*"]}`)
	if code := forceDelete(forcer, "keep", ""); code != "AccessDenied" {
		c.Fatalf("force-delete of a denied prefix: got %q, want AccessDenied", code)
	}
	if n := versions("keep/"); n != 2 {
		c.Fatalf("keep/ after a refused force-delete: %d versions, want 2", n)
	}
	if code := forceDelete(forcer, "doc", "null"); code != "InvalidArgument" {
		c.Fatalf("force-delete with a version ID: got %q, want InvalidArgument", code)
	}
	if n := versions("doc"); n != 2 {
		c.Fatalf("doc after a refused force-delete with a version ID: %d versions, want 2", n)
	}
	if code := forceDelete(forcer, "doc", ""); code != "" {
		c.Fatalf("force-delete with s3:ForceDeleteObject: got %q, want success", code)
	}
	if n := versions("doc"); n != 0 {
		c.Fatalf("doc after force-delete: %d versions, want 0", n)
	}

	// The keys under "<object>/" are checked too
	// (fork/notes/163-review12-locks.md): a Deny on "protected/*" holds
	// against a force-delete of "protected", for a user allowed s3:*.
	put("protected/secret")
	scoped := newUser("fd-scoped", `
{"Effect":"Allow","Action":["s3:*"],"Resource":["arn:aws:s3:::BUCKET","arn:aws:s3:::BUCKET/*"]},
{"Effect":"Deny","Action":["s3:*"],"Resource":["arn:aws:s3:::BUCKET/protected/*"]}`)
	if code := forceDelete(scoped, "protected", ""); code != "AccessDenied" {
		c.Fatalf("force-delete of a prefix denied as \"protected/*\": got %q, want AccessDenied", code)
	}
	if n := versions("protected/"); n != 1 {
		c.Fatalf("protected/ after a refused force-delete: %d versions, want 1", n)
	}

	// An Allow on the single key "dir" does not reach "dir/child".
	put("dir/child")
	single := newUser("fd-single", `
{"Effect":"Allow","Action":["s3:DeleteObject","s3:ForceDeleteObject"],"Resource":["arn:aws:s3:::BUCKET/dir"]}`)
	if code := forceDelete(single, "dir", ""); code != "AccessDenied" {
		c.Fatalf("force-delete with an Allow on the single key: got %q, want AccessDenied", code)
	}
	if n := versions("dir/"); n != 1 {
		c.Fatalf("dir/ after a refused force-delete: %d versions, want 1", n)
	}
	// The same with the name "dir/" (fork/notes/166-review13-force-delete.md).
	if code := forceDelete(single, "dir/", ""); code != "AccessDenied" {
		c.Fatalf("force-delete of \"dir/\" with an Allow on the single key: got %q, want AccessDenied", code)
	}
	if n := versions("dir/"); n != 1 {
		c.Fatalf("dir/ after a refused force-delete of \"dir/\": %d versions, want 1", n)
	}

	// A force-delete of "exact/" also removes the object "exact": it
	// shares the directory deleted. An Allow on "exact/*" only, or a Deny
	// on "exact" by wildcard, refuses it
	// (fork/notes/169-review14-force-delete-exact.md).
	put("exact")
	put("exact")
	put("exact/child")
	prefixOnly := newUser("fd-prefix-only", `
{"Effect":"Allow","Action":["s3:DeleteObject","s3:ForceDeleteObject"],"Resource":["arn:aws:s3:::BUCKET/exact/*"]}`)
	wildDeny := newUser("fd-wild-deny", `
{"Effect":"Allow","Action":["s3:*"],"Resource":["arn:aws:s3:::BUCKET","arn:aws:s3:::BUCKET/*"]},
{"Effect":"Deny","Action":["s3:ForceDeleteObject"],"Resource":["arn:aws:s3:::BUCKET/exac?"]}`)
	// keyVersions counts the versions of key itself; a listing need not
	// show a key nested under an object, so exact/child is checked by HEAD.
	keyVersions := func(key string) int {
		c.Helper()
		n := 0
		for oi := range s.client.ListObjects(ctx, bucket, minio.ListObjectsOptions{Prefix: key, WithVersions: true}) {
			if oi.Err != nil {
				c.Fatalf("list %s: %v", key, oi.Err)
			}
			if oi.Key == key {
				n++
			}
		}
		return n
	}
	childThere := func() bool {
		_, err := s.client.StatObject(ctx, bucket, "exact/child", minio.StatObjectOptions{})
		return err == nil
	}
	for name, client := range map[string]*minio.Client{"an Allow on \"exact/*\" only": prefixOnly, "a Deny on \"exac?\"": wildDeny} {
		if code := forceDelete(client, "exact/", ""); code != "AccessDenied" {
			c.Fatalf("force-delete of \"exact/\" with %s: got %q, want AccessDenied", name, code)
		}
		if n := keyVersions("exact"); n != 2 || !childThere() {
			c.Fatalf("after a refused force-delete of \"exact/\" with %s: exact has %d versions (want 2), exact/child there %v (want true)", name, n, childThere())
		}
	}
	if code := forceDelete(s.client, "exact/", ""); code != "" {
		c.Fatalf("root force-delete of \"exact/\": got %q, want success", code)
	}
	if n := keyVersions("exact"); n != 0 || childThere() {
		c.Fatalf("after root force-delete of \"exact/\": exact has %d versions (want 0), exact/child there %v (want false)", n, childThere())
	}

	// Without an object "pre", a force-delete of "pre/" removes the keys
	// under it only, and an Allow on "pre/*" is enough. An object under a
	// delete marker is still there: "marked/" stays refused
	// (fork/notes/172-force-delete-prefix-only.md).
	put("pre/a")
	put("pre/b")
	put("marked")
	if err := s.client.RemoveObject(ctx, bucket, "marked", minio.RemoveObjectOptions{}); err != nil {
		c.Fatalf("delete marker on marked: %v", err)
	}
	put("marked/a")
	prefixScope := newUser("fd-prefix-scope", `
{"Effect":"Allow","Action":["s3:DeleteObject","s3:ForceDeleteObject"],"Resource":["arn:aws:s3:::BUCKET/pre/*","arn:aws:s3:::BUCKET/marked/*"]}`)
	if code := forceDelete(prefixScope, "pre/", ""); code != "" {
		c.Fatalf("force-delete of \"pre/\" with an Allow on \"pre/*\" and no object \"pre\": got %q, want success", code)
	}
	if n := versions("pre/"); n != 0 {
		c.Fatalf("pre/ after force-delete: %d versions, want 0", n)
	}
	if code := forceDelete(prefixScope, "marked/", ""); code != "AccessDenied" {
		c.Fatalf("force-delete of \"marked/\" with \"marked\" under a delete marker: got %q, want AccessDenied", code)
	}
	if n := keyVersions("marked"); n != 2 {
		c.Fatalf("marked after a refused force-delete: %d versions, want 2 (a version and its delete marker)", n)
	}

	// Root (s3:*) keeps force-delete of a prefix.
	if code := forceDelete(s.client, "keep", ""); code != "" {
		c.Fatalf("root force-delete: got %q, want success", code)
	}
	if n := versions("keep/"); n != 0 {
		c.Fatalf("keep/ after root force-delete: %d versions, want 0", n)
	}

	// A name ending in "/" is not taken for a version ID: delOpts gives
	// such names the "null" version, which is not the request's own.
	if code := forceDelete(s.client, "trail/", ""); code != "" {
		c.Fatalf("root force-delete of \"trail/\": got %q, want success", code)
	}
	if n := versions("trail/"); n != 0 {
		c.Fatalf("trail/ after root force-delete: %d versions, want 0", n)
	}

	// The audit entry names the key deleted, not the resource checked for
	// the keys under it (fork/notes/166-review13-force-delete.md).
	audited := auditObjects(ctx, c)
	put("audited/a")
	if code := forceDelete(s.client, "audited", ""); code != "" {
		c.Fatalf("root force-delete of \"audited\": got %q, want success", code)
	}
	if got := audited("DeleteObject"); got != "audited" {
		c.Fatalf("audit entry of a force-delete names %q, want \"audited\"", got)
	}
}

// auditAPIEntry is the part of an audit entry the tests read.
type auditAPIEntry struct {
	API struct {
		Name   string `json:"name"`
		Object string `json:"object"`
	} `json:"api"`
}

// auditObjects sends the audit log to a test webhook until the test ends.
// The function it returns waits for an entry of the API and returns the
// object that entry names.
func auditObjects(ctx context.Context, c *check) func(api string) string {
	c.Helper()
	var mu sync.Mutex
	var entries []auditAPIEntry
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		dec := json.NewDecoder(bytes.NewReader(body))
		for {
			var e auditAPIEntry
			if dec.Decode(&e) != nil {
				break
			}
			mu.Lock()
			entries = append(entries, e)
			mu.Unlock()
		}
	}))
	c.Cleanup(srv.Close)
	endpoint, err := xnet.ParseHTTPURL(srv.URL)
	if err != nil {
		c.Fatal(err)
	}
	cfg := logtarget.Config{
		Enabled:  true,
		Name:     "force-delete-test",
		Endpoint: endpoint,
		// Without a queue the channel is unbuffered, and an entry that
		// arrives while the previous one is being posted is dropped.
		QueueSize:   1000,
		HTTPTimeout: 5 * time.Second,
		LogOnceIf:   func(context.Context, error, string, ...any) {},
	}
	if errs := logger.UpdateAuditWebhooks(ctx, map[string]logtarget.Config{"force-delete-test": cfg}); len(errs) > 0 {
		c.Fatalf("audit webhook: %v", errs)
	}
	c.Cleanup(func() { logger.UpdateAuditWebhooks(context.Background(), nil) })
	return func(api string) string {
		c.Helper()
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			mu.Lock()
			for _, e := range entries {
				if e.API.Name == api {
					mu.Unlock()
					return e.API.Object
				}
			}
			mu.Unlock()
		}
		c.Fatalf("no audit entry for %s", api)
		return ""
	}
}
