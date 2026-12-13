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
	"strings"
	"testing"
	"time"

	"github.com/minio/minio/internal/bucket/lifecycle"
)

// TestEvalLifecycleOnMoveReadsCurrentConfig: decommission and rebalance
// decide per version with the lifecycle configured at that moment, so a
// rule removed during a run stops expiring versions at once; see
// fork/notes/157-decom-lifecycle-current.md.
func TestEvalLifecycleOnMoveReadsCurrentConfig(t *testing.T) {
	const bucket, object = "decom", "doc.txt"
	obj, dirs, err := prepareErasure16(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer obj.Shutdown(t.Context())
	defer removeRoots(dirs)
	setObjectLayer(obj)
	expireAll := `<LifecycleConfiguration><Rule><ID>expire</ID><Status>Enabled</Status><Filter></Filter>` +
		`<Expiration><Date>2020-01-01T00:00:00Z</Date></Expiration></Rule></LifecycleConfiguration>`
	lc, err := lifecycle.ParseLifecycleConfig(strings.NewReader(expireAll))
	if err != nil {
		t.Fatal(err)
	}
	globalBucketMetadataSys = NewBucketMetadataSys()
	globalBucketObjectLockSys = &BucketObjectLockSys{}
	globalBucketVersioningSys = &BucketVersioningSys{}
	now := time.Now()
	withRule := BucketMetadata{
		Name: bucket, Created: now,
		LifecycleConfigXML: []byte(expireAll), LifecycleConfigUpdatedAt: now,
		lifecycleConfig: lc,
	}
	fi := FileInfo{Volume: bucket, Name: object, IsLatest: true, ModTime: now.Add(-time.Hour), Size: 4}

	globalBucketMetadataSys.Set(bucket, withRule)
	if _, evt := evalLifecycleOnMove(t.Context(), bucket, object, fi); !evt.Action.Delete() {
		t.Fatalf("with the rule: action %v, want a delete", evt.Action)
	}

	// The rule is removed while the run goes on.
	globalBucketMetadataSys.Set(bucket, BucketMetadata{Name: bucket, Created: now})
	if _, evt := evalLifecycleOnMove(t.Context(), bucket, object, fi); evt.Action != lifecycle.NoneAction {
		t.Errorf("after the rule is removed: action %v, want none (the version must be moved)", evt.Action)
	}

	if _, evt := evalLifecycleOnMove(t.Context(), minioMetaBucket, object, fi); evt.Action != lifecycle.NoneAction {
		t.Errorf("%s: action %v, want none", minioMetaBucket, evt.Action)
	}
}
