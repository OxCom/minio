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
	"encoding/xml"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/minio/minio/internal/bucket/lifecycle"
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

	t.Run("tiered version", func(t *testing.T) {
		const bucket, key = "unver", "tiered.txt"
		b := newDecomNewerBench(t, bucket, "")
		b.drain()
		if _, err := b.z.PutObject(t.Context(), bucket, key, b.reader("new-data"), ObjectOptions{}); err != nil {
			t.Fatal(err)
		}
		// The version decommissionPool moves when its data is in a tier.
		moved := FileInfo{
			Volume:              bucket,
			Name:                key,
			ModTime:             old,
			Size:                8,
			TransitionStatus:    lifecycle.TransitionComplete,
			TransitionedObjName: "tier/" + key,
			TransitionTier:      "WARM",
			Metadata:            map[string]string{},
		}
		err := b.z.DecomTieredObject(t.Context(), bucket, key, moved, ObjectOptions{
			VersionID:    nullVersionID,
			MTime:        old,
			SrcPoolIdx:   0,
			DataMovement: true,
		})
		if !isDataMovementSuperseded(err) {
			t.Errorf("move: err = %v, want a superseded DataMovementOverwriteErr", err)
		}
		if got := b.pool1Body(bucket, key); got != "new-data" {
			t.Errorf("pool 1 serves %q, want new-data", got)
		}
	})
}

// setVersioning changes the bucket's versioning status.
func (b *decomNewerBench) setVersioning(bucket, status string) {
	b.t.Helper()
	vcfg := versioning.Versioning{Status: versioning.State(status)}
	vcfgXML, err := xml.Marshal(vcfg)
	if err != nil {
		b.t.Fatal(err)
	}
	meta := BucketMetadata{Name: bucket, Created: time.Now()}
	meta.VersioningConfigXML, meta.VersioningConfigUpdatedAt, meta.versioningConfig = vcfgXML, time.Now(), &vcfg
	globalBucketMetadataSys.Set(bucket, meta)
}

// A multipart version moved by decommission is compared with the target's
// copy of the same version, not with its null version: a newer null
// version written after the drain began must not make decommission drop
// an older version. See fork/notes/164-review13-data-movement.md.
func TestDecomMultipartVersionKeepsItsID(t *testing.T) {
	const bucket, key = "mpver", "big.bin"
	b := newDecomNewerBench(t, bucket, string(versioning.Enabled))
	p0, p1 := b.z.serverPools[0], b.z.serverPools[1]
	old := time.Now().Add(-10 * time.Minute)

	up, err := p0.NewMultipartUpload(t.Context(), bucket, key, ObjectOptions{Versioned: true})
	if err != nil {
		t.Fatal(err)
	}
	pi, err := p0.PutObjectPart(t.Context(), bucket, key, up.UploadID, 1, b.reader("old-version"), ObjectOptions{Versioned: true})
	if err != nil {
		t.Fatal(err)
	}
	v1, err := p0.CompleteMultipartUpload(t.Context(), bucket, key, up.UploadID,
		[]CompletePart{{PartNumber: 1, ETag: pi.ETag}}, ObjectOptions{Versioned: true, MTime: old})
	if err != nil {
		t.Fatal(err)
	}

	b.setVersioning(bucket, string(versioning.Suspended))
	b.drain()
	if _, err := b.z.PutObject(t.Context(), bucket, key, b.reader("new-null"), ObjectOptions{VersionSuspended: true}); err != nil {
		t.Fatal(err)
	}
	if err := b.z.decommissionPool(t.Context(), 0, p0, decomBucketInfo{Name: bucket}); err != nil {
		t.Fatalf("decommissionPool: %v", err)
	}

	if _, err := p1.GetObjectInfo(t.Context(), bucket, key, ObjectOptions{VersionID: v1.VersionID}); err != nil {
		t.Errorf("version %s on pool 1: %v", v1.VersionID, err)
	}
	if _, err := p1.GetObjectInfo(t.Context(), bucket, key, ObjectOptions{VersionID: nullVersionID}); err != nil {
		t.Errorf("null version on pool 1: %v", err)
	}
}

// A drain moves a key whose versions are partly in a remote tier and
// partly on disk, keeps a newer write on pool 1, and empties pool 0.
// See fork/notes/164-review13-data-movement.md.
func TestDecomMixedTieredAndDiskVersions(t *testing.T) {
	const bucket, key = "mixver", "obj.bin"
	b := newDecomNewerBench(t, bucket, string(versioning.Enabled))
	p0, p1 := b.z.serverPools[0], b.z.serverPools[1]
	old := time.Now().Add(-10 * time.Minute)

	v1, err := p0.PutObject(t.Context(), bucket, key, b.reader("v1-disk"), ObjectOptions{Versioned: true, MTime: old})
	if err != nil {
		t.Fatal(err)
	}
	v2ID := uuid.New().String()
	if err := p0.DecomTieredObject(t.Context(), bucket, key, FileInfo{
		Volume:              bucket,
		Name:                key,
		VersionID:           v2ID,
		ModTime:             old.Add(time.Minute),
		Size:                100,
		TransitionStatus:    lifecycle.TransitionComplete,
		TransitionedObjName: "tier/" + key + "/" + v2ID,
		TransitionTier:      "WARM",
		Metadata:            map[string]string{},
	}, ObjectOptions{VersionID: v2ID}); err != nil {
		t.Fatalf("tiered version on pool 0: %v", err)
	}

	b.setVersioning(bucket, string(versioning.Suspended))
	b.drain()
	if _, err := b.z.PutObject(t.Context(), bucket, key, b.reader("new-null"), ObjectOptions{VersionSuspended: true}); err != nil {
		t.Fatal(err)
	}
	if err := b.z.decommissionPool(t.Context(), 0, p0, decomBucketInfo{Name: bucket}); err != nil {
		t.Fatalf("decommissionPool: %v", err)
	}

	if _, err := p1.GetObjectInfo(t.Context(), bucket, key, ObjectOptions{VersionID: v1.VersionID}); err != nil {
		t.Errorf("on-disk version missing on pool 1: %v", err)
	}
	if oi, err := p1.GetObjectInfo(t.Context(), bucket, key, ObjectOptions{VersionID: v2ID}); err != nil {
		t.Errorf("tiered version missing on pool 1: %v", err)
	} else if !oi.IsRemote() {
		t.Errorf("tiered version on pool 1 is not remote")
	}
	if got := b.pool1Body(bucket, key); got != "new-null" {
		t.Errorf("pool 1 serves %q, want new-null", got)
	}
	if _, err := p0.GetObjectInfo(t.Context(), bucket, key, ObjectOptions{VersionID: v1.VersionID}); err == nil {
		t.Errorf("source version left on pool 0")
	}
}

// A drain counts a tiered version superseded by a newer write as moved,
// and deletes the source. See fork/notes/164-review13-data-movement.md.
func TestDecomTieredSupersededDeletesSource(t *testing.T) {
	const bucket, key = "tiersup", "t.bin"
	b := newDecomNewerBench(t, bucket, "")
	p0 := b.z.serverPools[0]
	if err := p0.DecomTieredObject(t.Context(), bucket, key, FileInfo{
		Volume:              bucket,
		Name:                key,
		VersionID:           nullVersionID,
		ModTime:             time.Now().Add(-10 * time.Minute),
		Size:                100,
		TransitionStatus:    lifecycle.TransitionComplete,
		TransitionedObjName: "tier/" + key,
		TransitionTier:      "WARM",
		Metadata:            map[string]string{},
	}, ObjectOptions{VersionID: nullVersionID}); err != nil {
		t.Fatalf("tiered version on pool 0: %v", err)
	}
	b.drain()
	if _, err := b.z.PutObject(t.Context(), bucket, key, b.reader("fresh-write"), ObjectOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := b.z.decommissionPool(t.Context(), 0, p0, decomBucketInfo{Name: bucket}); err != nil {
		t.Fatalf("decommissionPool: %v", err)
	}
	if got := b.pool1Body(bucket, key); got != "fresh-write" {
		t.Errorf("pool 1 serves %q, want fresh-write", got)
	}
	if _, err := p0.GetObjectInfo(t.Context(), bucket, key, ObjectOptions{}); err == nil {
		t.Errorf("superseded tiered source left on pool 0")
	}
}

// Moving a tiered version waits for a write in progress in the target
// pool. See fork/notes/164-review13-data-movement.md.
func TestDecomTieredWaitsForOtherPool(t *testing.T) {
	const bucket, key = "tierlock", "t.bin"
	b := newDecomNewerBench(t, bucket, "")
	b.drain()
	lk := b.z.serverPools[1].getHashedSet(key).NewNSLock(bucket, key)
	lkctx, err := lk.GetLock(t.Context(), globalOperationTimeout)
	if err != nil {
		t.Fatal(err)
	}
	defer lk.Unlock(lkctx)
	mtime := time.Now().Add(-time.Minute)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	err = b.z.DecomTieredObject(ctx, bucket, key, FileInfo{
		Volume:              bucket,
		Name:                key,
		ModTime:             mtime,
		Size:                10,
		TransitionStatus:    lifecycle.TransitionComplete,
		TransitionedObjName: "tier/" + key,
		TransitionTier:      "WARM",
		Metadata:            map[string]string{},
	}, ObjectOptions{VersionID: nullVersionID, MTime: mtime, SrcPoolIdx: 0, DataMovement: true})
	if err == nil {
		t.Errorf("moving a tiered version did not wait for the write in pool 1")
	}
}

// A rebalance moves a multipart version under its own ID next to a newer
// null version. See fork/notes/164-review13-data-movement.md.
func TestRebalanceMultipartVersionKeepsItsID(t *testing.T) {
	const bucket, key = "rebmp", "big.bin"
	b := newDecomNewerBench(t, bucket, string(versioning.Enabled))
	p0, p1 := b.z.serverPools[0], b.z.serverPools[1]

	up, err := p0.NewMultipartUpload(t.Context(), bucket, key, ObjectOptions{Versioned: true})
	if err != nil {
		t.Fatal(err)
	}
	pi, err := p0.PutObjectPart(t.Context(), bucket, key, up.UploadID, 1, b.reader("old-mp"), ObjectOptions{Versioned: true})
	if err != nil {
		t.Fatal(err)
	}
	v1, err := p0.CompleteMultipartUpload(t.Context(), bucket, key, up.UploadID,
		[]CompletePart{{PartNumber: 1, ETag: pi.ETag}}, ObjectOptions{Versioned: true, MTime: time.Now().Add(-10 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	b.setVersioning(bucket, string(versioning.Suspended))
	b.drain()
	if _, err := b.z.PutObject(t.Context(), bucket, key, b.reader("new-null"), ObjectOptions{VersionSuspended: true}); err != nil {
		t.Fatal(err)
	}
	gr, err := p0.GetObjectNInfo(t.Context(), bucket, key, nil, http.Header{},
		ObjectOptions{VersionID: v1.VersionID, NoDecryption: true, NoLock: true, NoAuditLog: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.z.rebalanceObject(t.Context(), 0, bucket, gr); err != nil {
		t.Fatalf("rebalanceObject: %v", err)
	}
	if _, err := p1.GetObjectInfo(t.Context(), bucket, key, ObjectOptions{VersionID: v1.VersionID}); err != nil {
		t.Errorf("multipart version %s missing on pool 1: %v", v1.VersionID, err)
	}
	if got := b.pool1Body(bucket, key); got != "new-null" {
		t.Errorf("pool 1 serves %q, want new-null", got)
	}
}
