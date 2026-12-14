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
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/minio/minio/internal/dsync"
)

// A lifecycle all-versions expiry waits for a write in progress in another
// pool than pool 0: it re-checks the newest version and then deletes every
// version, and a write landing in between would be deleted unseen.
// See fork/notes/163-review12-locks.md.
func TestExpireAllVersionsWaitsForOtherPool(t *testing.T) {
	const bucket, object = "ilm-lock", "doc.txt"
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
		return z.serverPools[1].PutObject(t.Context(), bucket, object, r, o)
	}, "del-all=true", time.Now().Add(-48*time.Hour))

	// The lock a write in pool 1 holds while it commits.
	lk := z.serverPools[1].getHashedSet(object).NewNSLock(bucket, object)
	lkctx, err := lk.GetLock(t.Context(), globalOperationTimeout)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	_, err = z.DeleteObject(ctx, bucket, object, ObjectOptions{
		Expiration:         ExpirationOptions{Expire: true},
		Versioned:          true,
		DeletePrefix:       true,
		DeletePrefixObject: true,
	})
	cancel()
	lk.Unlock(lkctx) // counting reads under the object's lock
	if err == nil {
		t.Errorf("expiry did not wait for the write in pool 1")
	}
	if n := countVersions(t, z, 1, bucket, object, v1.VersionID); n != 1 {
		t.Errorf("version deleted while a write in pool 1 held the object")
	}

	if err = expireAll(z, t, bucket, object); err != nil {
		t.Fatalf("expiry after the write: %v", err)
	}
	if n := countVersions(t, z, 1, bucket, object, v1.VersionID); n != 0 {
		t.Errorf("expired version left after the write finished")
	}
}

// A batch expiry deletes every version of an object as a lifecycle
// expiry does, so it waits for a write in progress in another pool too. A
// delete of a config file in .minio.sys does not wait: it would hang until
// the restart after a drain. See
// fork/notes/170-review14-batch-expire-locks.md.
func TestBatchExpireWaitsForOtherPool(t *testing.T) {
	const bucket, object, config = "batch-lock", "doc.txt", "config/lock-test.json"
	obj, dirs, err := prepareErasurePools()
	if err != nil {
		t.Fatal(err)
	}
	defer obj.Shutdown(t.Context())
	defer removeRoots(dirs)
	setObjectLayer(obj)
	if err = obj.MakeBucket(t.Context(), bucket, MakeBucketOptions{}); err != nil {
		t.Fatal(err)
	}
	z := obj.(*erasureServerPools)
	pool1Put := func(bucket, object string) {
		t.Helper()
		r := mustGetPutObjReader(t, bytes.NewReader([]byte(object)), int64(len(object)), "", "")
		if _, err := z.serverPools[1].PutObject(t.Context(), bucket, object, r, ObjectOptions{}); err != nil {
			t.Fatalf("put %s/%s: %v", bucket, object, err)
		}
	}
	// deleteHeld deletes object as an exact-object prefix delete while a
	// write in pool 1 holds it.
	deleteHeld := func(bucket, object string) error {
		t.Helper()
		lk := z.serverPools[1].getHashedSet(object).NewNSLock(bucket, object)
		lkctx, err := lk.GetLock(t.Context(), globalOperationTimeout)
		if err != nil {
			t.Fatal(err)
		}
		defer lk.Unlock(lkctx)
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		_, err = z.DeleteObject(ctx, bucket, object, ObjectOptions{
			DeletePrefix:       true,
			DeletePrefixObject: true,
		})
		return err
	}

	pool1Put(bucket, object)
	if err := deleteHeld(bucket, object); err == nil {
		t.Errorf("batch expiry did not wait for the write in pool 1")
	}
	if _, err := z.serverPools[1].GetObjectInfo(t.Context(), bucket, object, ObjectOptions{}); err != nil {
		t.Errorf("object deleted while a write in pool 1 held it")
	}

	pool1Put(minioMetaBucket, config)
	if err := deleteHeld(minioMetaBucket, config); err != nil {
		t.Errorf("config delete waited for pool 1: %v", err)
	}
}

// With one pool in a distributed setup, an expiry still waits for a write
// to another erasure set than the one pool 0's lock covers.
func TestExpirySinglePoolWaitsForOtherSet(t *testing.T) {
	defer func(dist bool) { globalIsDistErasure = dist }(globalIsDistErasure)
	globalIsDistErasure = true

	pool0 := lockTestPool(0, nodeLockers("n1", "n2", "n3", "n4"), nodeLockers("n5", "n6", "n7", "n8"))
	z := &erasureServerPools{serverPools: []*erasureSets{pool0}}
	var object string
	for i := range 100 {
		if name := fmt.Sprintf("key-%d", i); pool0.getHashedSetIndex(name) == 1 {
			object = name
			break
		}
	}
	for _, c := range []struct {
		name string
		opts ObjectOptions
	}{
		{"lifecycle", ObjectOptions{Expiration: ExpirationOptions{Expire: true}, DeletePrefix: true, DeletePrefixObject: true}},
		{"batch", ObjectOptions{DeletePrefix: true, DeletePrefixObject: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			write := pool0.getHashedSet(object).NewNSLock("bkt", object)
			wctx, err := write.GetLock(t.Context(), globalOperationTimeout)
			if err != nil {
				t.Fatal(err)
			}
			defer write.Unlock(wctx)
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if _, err := z.DeleteObject(ctx, "bkt", object, c.opts); err == nil {
				t.Errorf("expiry did not wait for the write to pool 0's set 1")
			}
		})
	}
}

// namedLocker is a lock server standing for one node: sets on the same
// node share it.
type namedLocker struct {
	*localLocker
	name string
}

func (n *namedLocker) String() string { return n.name }

func nodeLockers(names ...string) []dsync.NetLocker {
	out := make([]dsync.NetLocker, len(names))
	for i, name := range names {
		out[i] = &namedLocker{localLocker: newLocker(), name: "http://" + name + ":9000"}
	}
	return out
}

// lockTestPool is a pool whose sets use the given lock servers.
func lockTestPool(idx int, setLockers ...[]dsync.NetLocker) *erasureSets {
	pool := &erasureSets{
		poolIndex:        idx,
		setCount:         len(setLockers),
		distributionAlgo: formatErasureVersionV3DistributionAlgoV3,
		deploymentID:     uuid.New(),
	}
	ns := newNSLock(true)
	for i, lockers := range setLockers {
		pool.sets = append(pool.sets, &erasureObjects{
			poolIndex:  idx,
			setIndex:   i,
			nsMutex:    ns,
			getLockers: func() ([]dsync.NetLocker, string) { return lockers, "owner" },
		})
	}
	return pool
}

// lockOtherPoolsWithin runs lockOtherPools under z.NewNSLock, as
// DeleteObject does, with the given time limit, and releases both.
func lockOtherPoolsWithin(t *testing.T, z *erasureServerPools, object string, limit time.Duration) error {
	t.Helper()
	lk := z.NewNSLock("bkt", object)
	lkctx, err := lk.GetLock(t.Context(), globalOperationTimeout)
	if err != nil {
		t.Fatalf("z.NewNSLock: %v", err)
	}
	defer lk.Unlock(lkctx)
	ctx, cancel := context.WithTimeout(lkctx.Context(), limit)
	defer cancel()
	_, unlock, err := z.lockOtherPools(ctx, "bkt", object)
	if unlock != nil {
		unlock()
	}
	return err
}

// Two pools after pool 0 on the same nodes: the second is covered by the
// lock taken on the first, not locked again. See
// fork/notes/167-review13-pool-locks.md.
func TestLockOtherPoolsSharedLockServers(t *testing.T) {
	defer func(dist bool) { globalIsDistErasure = dist }(globalIsDistErasure)
	globalIsDistErasure = true

	pool0 := nodeLockers("n1", "n2", "n3", "n4")
	pools12 := nodeLockers("n5", "n6", "n7", "n8")
	z := &erasureServerPools{serverPools: []*erasureSets{
		lockTestPool(0, pool0), lockTestPool(1, pools12), lockTestPool(2, pools12),
	}}
	if err := lockOtherPoolsWithin(t, z, "obj", 2*time.Second); err != nil {
		t.Fatalf("lockOtherPools: %v", err)
	}
}

// A write in progress in pool 0's second set, on other nodes than its
// first set, holds back the lock. See fork/notes/167-review13-pool-locks.md.
func TestLockOtherPoolsPool0OtherSet(t *testing.T) {
	defer func(dist bool) { globalIsDistErasure = dist }(globalIsDistErasure)
	globalIsDistErasure = true

	pool0 := lockTestPool(0, nodeLockers("n1", "n2", "n3", "n4"), nodeLockers("n5", "n6", "n7", "n8"))
	for _, pools := range [][]*erasureSets{
		{pool0},
		{pool0, lockTestPool(1, nodeLockers("n9", "n10", "n11", "n12"))},
	} {
		t.Run(fmt.Sprintf("%d pools", len(pools)), func(t *testing.T) {
			z := &erasureServerPools{serverPools: pools}
			var object string
			for i := range 100 {
				if name := fmt.Sprintf("key-%d", i); pool0.getHashedSetIndex(name) == 1 {
					object = name
					break
				}
			}
			write := pool0.getHashedSet(object).NewNSLock("bkt", object)
			wctx, err := write.GetLock(t.Context(), globalOperationTimeout)
			if err != nil {
				t.Fatal(err)
			}
			if err := lockOtherPoolsWithin(t, z, object, time.Second); err == nil {
				t.Errorf("lockOtherPools got the lock while a write held pool 0's set 1")
			}
			write.Unlock(wctx)
			if err := lockOtherPoolsWithin(t, z, object, 2*time.Second); err != nil {
				t.Errorf("lockOtherPools after the write: %v", err)
			}
		})
	}
}
