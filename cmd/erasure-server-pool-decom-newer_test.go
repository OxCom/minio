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
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/minio/minio/internal/bucket/versioning"
)

// decomNewerBench is two pools with pool 0 marked as being drained.
type decomNewerBench struct {
	t *testing.T
	z *erasureServerPools
}

func newDecomNewerBench(t *testing.T, bucket, versioningStatus string) *decomNewerBench {
	t.Helper()
	obj, dirs, err := prepareErasurePools()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { obj.Shutdown(t.Context()); removeRoots(dirs) })
	setObjectLayer(obj)
	if err := obj.MakeBucket(t.Context(), bucket, MakeBucketOptions{}); err != nil {
		t.Fatal(err)
	}
	globalBucketMetadataSys = NewBucketMetadataSys()
	globalBucketObjectLockSys = &BucketObjectLockSys{}
	globalBucketVersioningSys = &BucketVersioningSys{}
	meta := BucketMetadata{Name: bucket, Created: time.Now()}
	if versioningStatus != "" {
		vcfg := versioning.Versioning{Status: versioning.State(versioningStatus)}
		vcfgXML, err := xml.Marshal(vcfg)
		if err != nil {
			t.Fatal(err)
		}
		meta.VersioningConfigXML, meta.VersioningConfigUpdatedAt, meta.versioningConfig = vcfgXML, time.Now(), &vcfg
	}
	globalBucketMetadataSys.Set(bucket, meta)
	return &decomNewerBench{t: t, z: obj.(*erasureServerPools)}
}

// drain marks pool 0 as being decommissioned, so writes skip it.
func (b *decomNewerBench) drain() {
	b.z.poolMetaMutex.Lock()
	b.z.poolMeta.Pools = make([]PoolStatus, len(b.z.serverPools))
	b.z.poolMeta.Pools[0].Decommission = &PoolDecommissionInfo{StartTime: time.Now()}
	b.z.poolMetaMutex.Unlock()
}

func (b *decomNewerBench) reader(s string) *PutObjReader {
	return mustGetPutObjReader(b.t, bytes.NewReader([]byte(s)), int64(len(s)), "", "")
}

// moveFromPool0 runs decommissionObject on key's copy in pool 0.
func (b *decomNewerBench) moveFromPool0(bucket, key string) error {
	b.t.Helper()
	gr, err := b.z.serverPools[0].GetObjectNInfo(b.t.Context(), bucket, key, nil, http.Header{},
		ObjectOptions{NoDecryption: true, NoLock: true, NoAuditLog: true})
	if err != nil {
		b.t.Fatal(err)
	}
	return b.z.decommissionObject(b.t.Context(), 0, bucket, gr)
}

// pool1Body is the content pool 1 serves for key.
func (b *decomNewerBench) pool1Body(bucket, key string) string {
	b.t.Helper()
	gr, err := b.z.serverPools[1].GetObjectNInfo(b.t.Context(), bucket, key, nil, http.Header{}, ObjectOptions{})
	if err != nil {
		b.t.Fatalf("pool 1 %s: %v", key, err)
	}
	defer gr.Close()
	body, err := io.ReadAll(gr)
	if err != nil {
		b.t.Fatal(err)
	}
	return string(body)
}

// A version moved by decommission does not replace a newer copy written
// after the drain began; see fork/notes/161-decom-keeps-newer.md.
func TestDecomKeepsNewerCopy(t *testing.T) {
	old := time.Now().Add(-10 * time.Minute)

	t.Run("unversioned overwrite", func(t *testing.T) {
		const bucket, key = "unver", "doc.txt"
		b := newDecomNewerBench(t, bucket, "")
		if _, err := b.z.serverPools[0].PutObject(t.Context(), bucket, key, b.reader("old-data"), ObjectOptions{MTime: old}); err != nil {
			t.Fatal(err)
		}
		b.drain()
		if _, err := b.z.PutObject(t.Context(), bucket, key, b.reader("new-data"), ObjectOptions{}); err != nil {
			t.Fatal(err)
		}
		if err := b.moveFromPool0(bucket, key); !isDataMovementSuperseded(err) {
			t.Errorf("move: err = %v, want a superseded DataMovementOverwriteErr", err)
		}
		if got := b.pool1Body(bucket, key); got != "new-data" {
			t.Errorf("pool 1 serves %q, want new-data", got)
		}
	})

	t.Run("multipart overwrite", func(t *testing.T) {
		const bucket, key = "unver", "mp.bin"
		b := newDecomNewerBench(t, bucket, "")
		p0 := b.z.serverPools[0]
		up, err := p0.NewMultipartUpload(t.Context(), bucket, key, ObjectOptions{})
		if err != nil {
			t.Fatal(err)
		}
		pi, err := p0.PutObjectPart(t.Context(), bucket, key, up.UploadID, 1, b.reader("old-data"), ObjectOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = p0.CompleteMultipartUpload(t.Context(), bucket, key, up.UploadID,
			[]CompletePart{{PartNumber: 1, ETag: pi.ETag}}, ObjectOptions{MTime: old}); err != nil {
			t.Fatal(err)
		}
		b.drain()
		if _, err := b.z.PutObject(t.Context(), bucket, key, b.reader("new-data"), ObjectOptions{}); err != nil {
			t.Fatal(err)
		}
		if err := b.moveFromPool0(bucket, key); !isDataMovementSuperseded(err) {
			t.Errorf("move: err = %v, want a superseded DataMovementOverwriteErr", err)
		}
		if got := b.pool1Body(bucket, key); got != "new-data" {
			t.Errorf("pool 1 serves %q, want new-data", got)
		}
	})

	t.Run("first move", func(t *testing.T) {
		const bucket, key = "unver", "only.txt"
		b := newDecomNewerBench(t, bucket, "")
		if _, err := b.z.serverPools[0].PutObject(t.Context(), bucket, key, b.reader("old-data"), ObjectOptions{MTime: old}); err != nil {
			t.Fatal(err)
		}
		b.drain()
		if err := b.moveFromPool0(bucket, key); err != nil {
			t.Fatalf("move: %v", err)
		}
		if got := b.pool1Body(bucket, key); got != "old-data" {
			t.Errorf("pool 1 serves %q, want old-data", got)
		}
	})

	t.Run("delete marker, versioning suspended", func(t *testing.T) {
		const bucket, key = "susp", "doc.txt"
		b := newDecomNewerBench(t, bucket, string(versioning.Suspended))
		p0 := b.z.serverPools[0]
		if _, err := p0.PutObject(t.Context(), bucket, key, b.reader("old-data"), ObjectOptions{VersionSuspended: true, MTime: old.Add(-time.Minute)}); err != nil {
			t.Fatal(err)
		}
		dm, err := p0.DeleteObject(t.Context(), bucket, key, ObjectOptions{VersionSuspended: true, MTime: old})
		if err != nil || !dm.DeleteMarker {
			t.Fatalf("null delete marker: %v %+v", err, dm)
		}
		b.drain()
		if _, err := b.z.PutObject(t.Context(), bucket, key, b.reader("new-data"), ObjectOptions{VersionSuspended: true}); err != nil {
			t.Fatal(err)
		}
		// The move decommissionPool makes for a delete marker.
		_, err = b.z.DeleteObject(t.Context(), bucket, key, ObjectOptions{
			Versioned:          true,
			VersionID:          nullVersionID,
			MTime:              old,
			SrcPoolIdx:         0,
			DataMovement:       true,
			DeleteMarker:       true,
			SkipDecommissioned: true,
			NoAuditLog:         true,
		})
		if !isDataMovementSuperseded(err) {
			t.Errorf("move: err = %v, want a superseded DataMovementOverwriteErr", err)
		}
		if got := b.pool1Body(bucket, key); got != "new-data" {
			t.Errorf("pool 1 serves %q, want new-data", got)
		}
	})
}
