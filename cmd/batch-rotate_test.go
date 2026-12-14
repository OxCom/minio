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
	"strings"
	"testing"
	"time"

	"github.com/minio/minio/internal/crypto"
	xhttp "github.com/minio/minio/internal/http"
	"github.com/tinylib/msgp/msgp"
	"gopkg.in/yaml.v3"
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

// The filter of a key rotation job takes the durations and the key name
// the template of `mc batch generate <alias> keyrotate` uses: "7d" and
// "kmskey". See fork/notes/168-keyrotate-template.md.
func TestKeyRotateFilterYAML(t *testing.T) {
	const day = 24 * time.Hour
	job := func(filter string) string {
		return `keyrotate:
  apiVersion: v1
  bucket: bucket
  encryption:
    type: sse-kms
    key: new-key
  flags:
    filter:
` + filter
	}
	cases := []struct {
		name     string
		filter   string
		newer    time.Duration
		older    time.Duration
		key      string
		errorMsg string
	}{
		{
			name:   "template durations and key",
			filter: "      newerThan: \"7d\"\n      olderThan: \"1d12h\"\n      kmskey: \"key-id\"\n",
			newer:  7 * day, older: day + 12*time.Hour, key: "key-id",
		},
		{
			name:   "template key name only",
			filter: "      kmskey: \"key-id\"\n",
			key:    "key-id",
		},
		{
			name:   "Go durations and kmskeyid",
			filter: "      newerThan: \"168h\"\n      kmskeyid: \"key-id\"\n",
			newer:  7 * day, key: "key-id",
		},
		{
			name:   "both key names, same key",
			filter: "      kmskey: \"key-id\"\n      kmskeyid: \"key-id\"\n",
			key:    "key-id",
		},
		{
			name:     "both key names, different keys",
			filter:   "      kmskey: \"key-a\"\n      kmskeyid: \"key-b\"\n",
			errorMsg: "kmskey and kmskeyid name different keys",
		},
		{
			name:     "bad duration",
			filter:   "      olderThan: \"7x\"\n",
			errorMsg: "7x",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var req BatchJobRequest
			err := yaml.Unmarshal([]byte(job(tc.filter)), &req)
			if tc.errorMsg != "" {
				if err == nil || !strings.Contains(err.Error(), tc.errorMsg) {
					t.Fatalf("error = %v, want one naming %q", err, tc.errorMsg)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			f := req.KeyRotate.Flags.Filter
			if time.Duration(f.NewerThan) != tc.newer || time.Duration(f.OlderThan) != tc.older || f.KMSKeyID != tc.key {
				t.Fatalf("filter = newerThan %v, olderThan %v, key %q; want %v, %v, %q",
					time.Duration(f.NewerThan), time.Duration(f.OlderThan), f.KMSKeyID, tc.newer, tc.older, tc.key)
			}
		})
	}
}

// A job stored before the durations became xtime.Duration still decodes:
// both encode a duration as a MessagePack int64.
func TestKeyRotateFilterStoredDurations(t *testing.T) {
	old := msgp.AppendMapHeader(nil, 2)
	old = msgp.AppendString(old, "NewerThan")
	old = msgp.AppendDuration(old, 7*24*time.Hour)
	old = msgp.AppendString(old, "OlderThan")
	old = msgp.AppendDuration(old, time.Hour)

	var f BatchKeyRotateFilter
	if _, err := f.UnmarshalMsg(old); err != nil {
		t.Fatal(err)
	}
	if time.Duration(f.NewerThan) != 7*24*time.Hour || time.Duration(f.OlderThan) != time.Hour {
		t.Fatalf("decoded newerThan %v, olderThan %v", time.Duration(f.NewerThan), time.Duration(f.OlderThan))
	}
}
