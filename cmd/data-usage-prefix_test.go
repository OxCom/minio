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
	"maps"
	"testing"
)

// TestPrefixUsagePerBucket: the prefix usage of a bucket shows that bucket's
// prefixes, whichever bucket was asked for first
// (fork/notes/151-prefix-usage-per-bucket.md).
func TestPrefixUsagePerBucket(t *testing.T) {
	ctx := t.Context()
	obj, dirs, err := prepareErasure16(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer obj.Shutdown(ctx)
	defer removeRoots(dirs)
	z := obj.(*erasureServerPools)

	buckets := map[string]string{
		getRandomBucketName(): "first-prefix",
		getRandomBucketName(): "second-prefix",
	}
	for bucket, prefix := range buckets {
		var c dataUsageCache
		c.Info.Name = bucket
		c.replace(bucket, "", dataUsageEntry{})
		c.replace(bucket+slashSeparator+prefix, bucket, dataUsageEntry{Size: 100})
		for _, pool := range z.serverPools {
			for _, er := range pool.sets {
				if err := c.save(ctx, er, bucket+slashSeparator+dataUsageCacheName); err != nil {
					t.Fatal(err)
				}
			}
		}
	}

	for bucket, prefix := range buckets {
		got, err := loadPrefixUsageFromBackend(ctx, obj, bucket)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]uint64{prefix: 100 * uint64(len(z.serverPools[0].sets))}
		if !maps.Equal(got, want) {
			t.Errorf("bucket %s: prefix usage %v, want %v", bucket, got, want)
		}
	}
}
