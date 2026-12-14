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
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/minio/minio/internal/bucket/lifecycle"
	"github.com/minio/minio/internal/bucket/versioning"
	xhttp "github.com/minio/minio/internal/http"
)

// expireAllVersionsLC: versions tagged del-all=true are expired with all
// their versions one day after they became current.
const expireAllVersionsLC = `<LifecycleConfiguration><Rule>
<ID>delete-all-versions</ID><Status>Enabled</Status>
<Filter><Tag><Key>del-all</Key><Value>true</Value></Tag></Filter>
<Expiration><Days>1</Days><ExpiredObjectAllVersions>true</ExpiredObjectAllVersions></Expiration>
</Rule></LifecycleConfiguration>`

// setExpireAllVersionsLC installs expireAllVersionsLC and versioning on
// bucket in a fresh bucket metadata system.
func setExpireAllVersionsLC(t *testing.T, bucket string) {
	t.Helper()
	setLifecycleXML(t, bucket, expireAllVersionsLC)
}

// setLifecycleXML installs a lifecycle configuration and versioning on
// bucket in a fresh bucket metadata system.
func setLifecycleXML(t *testing.T, bucket, lcXML string) {
	t.Helper()
	lc, err := lifecycle.ParseLifecycleConfig(strings.NewReader(lcXML))
	if err != nil {
		t.Fatal(err)
	}
	vcfg := versioning.Versioning{Status: "Enabled"}
	vcfgXML, err := xml.Marshal(vcfg)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	globalBucketMetadataSys = NewBucketMetadataSys()
	globalBucketObjectLockSys = &BucketObjectLockSys{}
	globalBucketVersioningSys = &BucketVersioningSys{}
	globalBucketMetadataSys.Set(bucket, BucketMetadata{
		Name:                      bucket,
		Created:                   now,
		LifecycleConfigXML:        []byte(lcXML),
		VersioningConfigXML:       vcfgXML,
		VersioningConfigUpdatedAt: now,
		LifecycleConfigUpdatedAt:  now,
		lifecycleConfig:           lc,
		versioningConfig:          &vcfg,
	})
}

// putVersion writes one version of key with the given tags and mod time.
func putVersion(t *testing.T, put func(*PutObjReader, ObjectOptions) (ObjectInfo, error), tags string, mtime time.Time) ObjectInfo {
	t.Helper()
	data := []byte("data")
	opts := ObjectOptions{Versioned: true, MTime: mtime, UserDefined: map[string]string{}}
	if tags != "" {
		opts.UserDefined[xhttp.AmzObjectTagging] = tags
	}
	oi, err := put(mustGetPutObjReader(t, bytes.NewReader(data), int64(len(data)), "", ""), opts)
	if err != nil {
		t.Fatal(err)
	}
	return oi
}

// expireAll is the delete the lifecycle expiry worker issues for an
// all-versions action (applyExpiryOnNonTransitionedObjects).
func expireAll(z *erasureServerPools, t *testing.T, bucket, object string) error {
	_, err := z.DeleteObject(t.Context(), bucket, encodeDirObject(object), ObjectOptions{
		Expiration:         ExpirationOptions{Expire: true},
		Versioned:          true,
		DeletePrefix:       true,
		DeletePrefixObject: true,
	})
	return err
}

// countVersions returns the versions of object a pool holds.
func countVersions(t *testing.T, z *erasureServerPools, pool int, bucket, object string, vids ...string) int {
	t.Helper()
	n := 0
	for _, vid := range vids {
		if _, err := z.serverPools[pool].GetObjectInfo(t.Context(), bucket, object, ObjectOptions{VersionID: vid}); err == nil {
			n++
		}
	}
	return n
}

// TestExpireAllVersionsRechecksLatest: an all-versions expiry evaluated on
// an old version must not delete the object when a newer version that the
// rule does not match was written before the delete ran; see
// fork/notes/156-ilm-expire-all-versions.md.
func TestExpireAllVersionsRechecksLatest(t *testing.T) {
	const bucket, object = "ilm", "doc.txt"
	old := time.Now().Add(-48 * time.Hour)

	t.Run("one pool", func(t *testing.T) {
		obj, dirs, err := prepareErasure16(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer obj.Shutdown(t.Context())
		defer removeRoots(dirs)
		setObjectLayer(obj)
		if err = obj.MakeBucket(t.Context(), bucket, MakeBucketOptions{VersioningEnabled: true}); err != nil {
			t.Fatal(err)
		}
		setExpireAllVersionsLC(t, bucket)
		z := obj.(*erasureServerPools)
		put := func(r *PutObjReader, o ObjectOptions) (ObjectInfo, error) {
			return obj.PutObject(t.Context(), bucket, object, r, o)
		}
		v1 := putVersion(t, put, "del-all=true", old)
		v2 := putVersion(t, put, "", time.Now())

		err = expireAll(z, t, bucket, object)
		if n := countVersions(t, z, 0, bucket, object, v1.VersionID, v2.VersionID); n != 2 {
			t.Errorf("versions left %d, want 2 (delete returned %v)", n, err)
		}
	})

	t.Run("two pools", func(t *testing.T) {
		obj, dirs, err := prepareErasurePools()
		if err != nil {
			t.Fatal(err)
		}
		defer obj.Shutdown(t.Context())
		defer removeRoots(dirs)
		setObjectLayer(obj)
		if err = obj.MakeBucket(t.Context(), bucket, MakeBucketOptions{VersioningEnabled: true}); err != nil {
			t.Fatal(err)
		}
		setExpireAllVersionsLC(t, bucket)
		z := obj.(*erasureServerPools)
		// The old, matching version in pool 1, the newer one in pool 2: the
		// placement of releases before fork/notes/152-pool-placement-existing.md.
		v1 := putVersion(t, func(r *PutObjReader, o ObjectOptions) (ObjectInfo, error) {
			return z.serverPools[0].PutObject(t.Context(), bucket, object, r, o)
		}, "del-all=true", old)
		v2 := putVersion(t, func(r *PutObjReader, o ObjectOptions) (ObjectInfo, error) {
			return z.serverPools[1].PutObject(t.Context(), bucket, object, r, o)
		}, "", time.Now())

		err = expireAll(z, t, bucket, object)
		if n := countVersions(t, z, 1, bucket, object, v2.VersionID); n != 1 {
			t.Errorf("newer version in pool 2 deleted (delete returned %v)", err)
		}
		if n := countVersions(t, z, 0, bucket, object, v1.VersionID); n != 1 {
			t.Errorf("version in pool 1 deleted although the object's latest version does not match the rule (delete returned %v)", err)
		}
	})

	t.Run("still matches", func(t *testing.T) {
		obj, dirs, err := prepareErasurePools()
		if err != nil {
			t.Fatal(err)
		}
		defer obj.Shutdown(t.Context())
		defer removeRoots(dirs)
		setObjectLayer(obj)
		if err = obj.MakeBucket(t.Context(), bucket, MakeBucketOptions{VersioningEnabled: true}); err != nil {
			t.Fatal(err)
		}
		setExpireAllVersionsLC(t, bucket)
		z := obj.(*erasureServerPools)
		v1 := putVersion(t, func(r *PutObjReader, o ObjectOptions) (ObjectInfo, error) {
			return z.serverPools[0].PutObject(t.Context(), bucket, object, r, o)
		}, "del-all=true", old.Add(-time.Hour))
		v2 := putVersion(t, func(r *PutObjReader, o ObjectOptions) (ObjectInfo, error) {
			return z.serverPools[1].PutObject(t.Context(), bucket, object, r, o)
		}, "del-all=true", old)

		if err = expireAll(z, t, bucket, object); err != nil {
			t.Fatalf("expire: %v", err)
		}
		if n := countVersions(t, z, 0, bucket, object, v1.VersionID) + countVersions(t, z, 1, bucket, object, v2.VersionID); n != 0 {
			t.Errorf("%d versions left, want 0: the rule matches the latest version", n)
		}
	})

	t.Run("delete marker expires", func(t *testing.T) {
		obj, dirs, err := prepareErasure16(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer obj.Shutdown(t.Context())
		defer removeRoots(dirs)
		setObjectLayer(obj)
		if err = obj.MakeBucket(t.Context(), bucket, MakeBucketOptions{VersioningEnabled: true}); err != nil {
			t.Fatal(err)
		}
		setLifecycleXML(t, bucket, `<LifecycleConfiguration><Rule><ID>dm</ID><Status>Enabled</Status><Filter></Filter><DelMarkerExpiration><Days>1</Days></DelMarkerExpiration></Rule></LifecycleConfiguration>`)
		z := obj.(*erasureServerPools)
		v1 := putVersion(t, func(r *PutObjReader, o ObjectOptions) (ObjectInfo, error) {
			return obj.PutObject(t.Context(), bucket, object, r, o)
		}, "", old.Add(-time.Hour))
		dm, err := obj.DeleteObject(t.Context(), bucket, object, ObjectOptions{Versioned: true, MTime: old})
		if err != nil || !dm.DeleteMarker {
			t.Fatalf("delete marker: %v %+v", err, dm)
		}

		if err = expireAll(z, t, bucket, object); err != nil {
			t.Fatalf("expire: %v", err)
		}
		if n := countVersions(t, z, 0, bucket, object, v1.VersionID); n != 0 {
			t.Errorf("version left under an expired delete marker")
		}
	})

	// A pool that holds the object without read quorum may hold its newest
	// version; the expiry must wait, not delete it unseen
	// (fork/notes/160-review12-gaps.md).
	t.Run("other pool without read quorum", func(t *testing.T) {
		obj, dirs, err := prepareErasurePools()
		if err != nil {
			t.Fatal(err)
		}
		defer obj.Shutdown(t.Context())
		defer removeRoots(dirs)
		setObjectLayer(obj)
		if err = obj.MakeBucket(t.Context(), bucket, MakeBucketOptions{VersioningEnabled: true}); err != nil {
			t.Fatal(err)
		}
		setExpireAllVersionsLC(t, bucket)
		z := obj.(*erasureServerPools)
		v1 := putVersion(t, func(r *PutObjReader, o ObjectOptions) (ObjectInfo, error) {
			return z.serverPools[0].PutObject(t.Context(), bucket, object, r, o)
		}, "del-all=true", old)
		putVersion(t, func(r *PutObjReader, o ObjectOptions) (ObjectInfo, error) {
			return z.serverPools[1].PutObject(t.Context(), bucket, object, r, o)
		}, "keep=true", time.Now())

		// Spoil xl.meta on drives of pool 1 until it loses read quorum;
		// the other drives keep the newer version.
		disks := z.serverPools[1].getHashedSet(object).getDisks()
		var spoiled int
		for _, d := range disks {
			if isErrReadQuorum(func() error {
				_, err := z.serverPools[1].GetObjectInfo(t.Context(), bucket, object, ObjectOptions{})
				return err
			}()) {
				break
			}
			meta := filepath.Join(d.Endpoint().Path, bucket, object, xlStorageFormatFile)
			if err := os.WriteFile(meta, []byte("spoiled"), 0o644); err != nil {
				t.Fatal(err)
			}
			spoiled++
		}
		intact := filepath.Join(disks[len(disks)-1].Endpoint().Path, bucket, object, xlStorageFormatFile)

		if err = expireAll(z, t, bucket, object); !isErrWriteQuorum(err) {
			t.Fatalf("expire with pool 1 unreadable (%d of %d xl.meta spoiled): err = %v, want InsufficientWriteQuorum", spoiled, len(disks), err)
		}
		if n := countVersions(t, z, 0, bucket, object, v1.VersionID); n != 1 {
			t.Errorf("pool 0 lost its version")
		}
		if _, err := os.Stat(intact); err != nil {
			t.Errorf("pool 1 lost the newer version on its intact drives: %v", err)
		}
	})
}
