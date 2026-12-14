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
	"fmt"
	"strings"

	"github.com/minio/madmin-go/v3"
	"github.com/minio/minio-go/v7"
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
}
