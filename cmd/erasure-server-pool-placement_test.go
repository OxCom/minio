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
	"testing"
)

// TestPutExistingObjectKeepsPool writes one key many times on two pools of
// equal free space. Every write after the first must land in the pool that
// already holds the key; see fork/notes/152-pool-placement-existing.md.
func TestPutExistingObjectKeepsPool(t *testing.T) {
	const writes = 20

	for _, versioned := range []bool{true, false} {
		name := "unversioned"
		if versioned {
			name = "versioned"
		}
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			obj, fsDirs, err := prepareErasurePools()
			if err != nil {
				t.Fatal("Unable to initialize 'Erasure' object layer.", err)
			}
			defer removeRoots(fsDirs)
			z := obj.(*erasureServerPools)

			bucket, object := "bucket", "key"
			if err = obj.MakeBucket(ctx, bucket, MakeBucketOptions{VersioningEnabled: versioned}); err != nil {
				t.Fatal(err)
			}

			var versionIDs []string
			for i := range writes {
				data := []byte{byte('a' + i)}
				oi, err := obj.PutObject(ctx, bucket, object,
					mustGetPutObjReader(t, bytes.NewReader(data), int64(len(data)), "", ""),
					ObjectOptions{Versioned: versioned})
				if err != nil {
					t.Fatalf("write %d: %v", i, err)
				}
				versionIDs = append(versionIDs, oi.VersionID)
			}

			perPool := make([]int, len(z.serverPools))
			for i, pool := range z.serverPools {
				if !versioned {
					if _, err := pool.GetObjectInfo(ctx, bucket, object, ObjectOptions{}); err == nil {
						perPool[i]++
					}
					continue
				}
				for _, vid := range versionIDs {
					if _, err := pool.GetObjectInfo(ctx, bucket, object, ObjectOptions{VersionID: vid}); err == nil {
						perPool[i]++
					}
				}
			}

			holding := 0
			for _, n := range perPool {
				if n > 0 {
					holding++
				}
			}
			if holding != 1 {
				t.Fatalf("key is held by %d pools after %d writes, per pool %v; want one pool", holding, writes, perPool)
			}
		})
	}
}
