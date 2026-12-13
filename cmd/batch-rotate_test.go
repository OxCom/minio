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
	"context"
	"testing"
	"time"

	"github.com/minio/minio/internal/crypto"
	xhttp "github.com/minio/minio/internal/http"
)

// TestKeyRotateKeepsVersion: a key-rotate batch job changes only the
// encryption key of a version. Its tags, Expires and modification time stay,
// so a newer delete marker stays the latest version; see
// fork/notes/153-key-rotate-metadata.md.
func TestKeyRotateKeepsVersion(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	obj, dirs, err := prepareErasure16(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer obj.Shutdown(context.Background())
	defer removeRoots(dirs)
	enableEncryption(t)
	defer resetCompressEncryption()

	const bucket, object = "rotate", "doc.txt"
	const tags = "owner=finance&class=restricted"
	const expires = "Wed, 21 Oct 2026 07:28:00 GMT"
	if err = obj.MakeBucket(ctx, bucket, MakeBucketOptions{VersioningEnabled: true}); err != nil {
		t.Fatal(err)
	}
	put := putSSES3Meta(ctx, t, obj, bucket, object, []byte("version one"),
		map[string]string{xhttp.AmzObjectTagging: tags, "expires": expires},
		ObjectOptions{Versioned: true})

	before, err := obj.GetObjectInfo(ctx, bucket, object, ObjectOptions{VersionID: put.VersionID})
	if err != nil {
		t.Fatal(err)
	}
	if before.UserTags != tags || before.Expires.IsZero() {
		t.Fatalf("setup: tags %q, expires %v", before.UserTags, before.Expires)
	}

	// A delete marker on top: the object is deleted for clients.
	time.Sleep(10 * time.Millisecond)
	if _, err = obj.DeleteObject(ctx, bucket, object, ObjectOptions{Versioned: true}); err != nil {
		t.Fatal(err)
	}

	job := &BatchJobKeyRotateV1{Bucket: bucket, Encryption: BatchJobKeyRotateEncryption{Type: sses3}}
	if err = job.KeyRotate(ctx, obj, before); err != nil {
		t.Fatal(err)
	}

	after, err := obj.GetObjectInfo(ctx, bucket, object, ObjectOptions{VersionID: put.VersionID})
	if err != nil {
		t.Fatal(err)
	}
	if after.UserDefined[crypto.MetaSealedKeyS3] == before.UserDefined[crypto.MetaSealedKeyS3] {
		t.Error("sealed key unchanged: the key was not rotated")
	}
	if after.UserTags != tags {
		t.Errorf("tags after rotation %q, want %q", after.UserTags, tags)
	}
	if !after.Expires.Equal(before.Expires) {
		t.Errorf("Expires after rotation %v, want %v", after.Expires, before.Expires)
	}
	if !after.ModTime.Equal(before.ModTime) {
		t.Errorf("mod time after rotation %v, want %v", after.ModTime, before.ModTime)
	}
	if latest, err := obj.GetObjectInfo(ctx, bucket, object, ObjectOptions{Versioned: true}); err == nil {
		t.Errorf("object readable after rotation (version %s): the delete marker is no longer the latest", latest.VersionID)
	}
}
