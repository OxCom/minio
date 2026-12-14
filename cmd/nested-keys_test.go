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
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// Objects nested under another object's name ("k/child" under "k") are
// kept when "k" alone is deleted, and found by the data-movement walk;
// see fork/notes/162-nested-keys.md.

// putNested writes "k" and "k/child" through the object layer.
func putNested(t *testing.T, obj ObjectLayer, bucket string, opts ObjectOptions) {
	t.Helper()
	for _, name := range []string{"k/child", "k"} {
		r := mustGetPutObjReader(t, bytes.NewReader([]byte(name)), int64(len(name)), "", "")
		if _, err := obj.PutObject(t.Context(), bucket, name, r, opts); err != nil {
			t.Fatalf("put %s: %v", name, err)
		}
	}
}

func exists(t *testing.T, obj ObjectLayer, bucket, name string) bool {
	t.Helper()
	_, err := obj.GetObjectInfo(t.Context(), bucket, name, ObjectOptions{})
	return err == nil
}

func TestDeleteObjectKeepsNestedKeys(t *testing.T) {
	const bucket = "nested"
	cases := []struct {
		name       string
		objectOnly bool
		deletes    int
		wantChild  bool
	}{
		{name: "exact object (data movement, lifecycle, batch expire)", objectOnly: true, deletes: 1, wantChild: true},
		{name: "exact object deleted again", objectOnly: true, deletes: 2, wantChild: true},
		{name: "prefix (force-delete)", objectOnly: false, deletes: 1, wantChild: false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			obj, dirs, err := prepareErasure16(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer obj.Shutdown(t.Context())
			defer removeRoots(dirs)
			setObjectLayer(obj)
			if err = obj.MakeBucket(t.Context(), bucket, MakeBucketOptions{}); err != nil {
				t.Fatal(err)
			}
			putNested(t, obj, bucket, ObjectOptions{})

			for range c.deletes {
				if _, err = obj.DeleteObject(t.Context(), bucket, "k", ObjectOptions{DeletePrefix: true, DeletePrefixObject: c.objectOnly}); err != nil {
					t.Fatal(err)
				}
			}
			if exists(t, obj, bucket, "k") {
				t.Errorf("k still exists")
			}
			if got := exists(t, obj, bucket, "k/child"); got != c.wantChild {
				t.Errorf("k/child exists = %v, want %v", got, c.wantChild)
			}
		})
	}
}

// Lifecycle "expire all versions" of "foo" leaves "foo/important" alone
// (review 12, F5).
func TestExpireAllVersionsKeepsNestedKeys(t *testing.T) {
	const bucket = "ilm-nest"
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
	child := putVersion(t, func(r *PutObjReader, o ObjectOptions) (ObjectInfo, error) {
		return obj.PutObject(t.Context(), bucket, "foo/important", r, o)
	}, "keep=true", time.Now())
	putVersion(t, func(r *PutObjReader, o ObjectOptions) (ObjectInfo, error) {
		return obj.PutObject(t.Context(), bucket, "foo", r, o)
	}, "del-all=true", time.Now().Add(-48*time.Hour))

	if err = expireAll(z, t, bucket, "foo"); err != nil {
		t.Fatalf("expire foo: %v", err)
	}
	if exists(t, obj, bucket, "foo") {
		t.Errorf("foo still exists")
	}
	if _, err := obj.GetObjectInfo(t.Context(), bucket, "foo/important", ObjectOptions{VersionID: child.VersionID}); err != nil {
		t.Errorf("foo/important lost with foo: %v", err)
	}
}

// Lifecycle "expire all versions" of "foo" in pool 0 leaves "foo/important"
// alone in pool 1, where "foo" itself is not; see
// fork/notes/165-review13-nested-keys.md.
func TestExpireAllVersionsKeepsNestedKeysInOtherPool(t *testing.T) {
	const bucket = "ilm-nest-pools"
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
	putVersion(t, func(r *PutObjReader, o ObjectOptions) (ObjectInfo, error) {
		return z.serverPools[0].PutObject(t.Context(), bucket, "foo", r, o)
	}, "del-all=true", time.Now().Add(-48*time.Hour))
	child := putVersion(t, func(r *PutObjReader, o ObjectOptions) (ObjectInfo, error) {
		return z.serverPools[1].PutObject(t.Context(), bucket, "foo/important", r, o)
	}, "keep=true", time.Now())

	if err = expireAll(z, t, bucket, "foo"); err != nil {
		t.Fatalf("expire foo: %v", err)
	}
	if exists(t, obj, bucket, "foo") {
		t.Errorf("foo still exists")
	}
	if _, err := z.serverPools[1].GetObjectInfo(t.Context(), bucket, "foo/important", ObjectOptions{VersionID: child.VersionID}); err != nil {
		t.Errorf("foo/important in pool 1 lost with foo: %v", err)
	}
}

// The decommission walk returns "k/child" under an object "k"; a listing
// does not.
func TestDecommissionWalkFindsNestedKeys(t *testing.T) {
	const bucket = "nested"
	obj, dirs, err := prepareErasure16(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer obj.Shutdown(t.Context())
	defer removeRoots(dirs)
	setObjectLayer(obj)
	if err = obj.MakeBucket(t.Context(), bucket, MakeBucketOptions{}); err != nil {
		t.Fatal(err)
	}
	putNested(t, obj, bucket, ObjectOptions{})
	set := obj.(*erasureServerPools).serverPools[0].sets[0]

	var walked []string
	if err := set.listObjectsToDecommission(t.Context(), decomBucketInfo{Name: bucket}, func(e metaCacheEntry) {
		if e.isObject() {
			walked = append(walked, e.name)
		}
	}); err != nil {
		t.Fatal(err)
	}
	slices.Sort(walked)
	if !slices.Equal(walked, []string{"k", "k/child"}) {
		t.Errorf("decommission walk: %v, want [k k/child]", walked)
	}

	res, err := obj.ListObjects(t.Context(), bucket, "", "", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Objects) != 1 || res.Objects[0].Name != "k" {
		t.Errorf("listing: %v, want only k (listings are unchanged)", res.Objects)
	}
}

// An exact-object delete keeps nested keys next to an object stored with
// a data directory, and next to a directory object.
// See fork/notes/165-review13-nested-keys.md.
func TestDeleteObjectKeepsNestedKeysDataDirAndDirObject(t *testing.T) {
	const bucket = "nested-big"
	obj, dirs, err := prepareErasure16(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer obj.Shutdown(t.Context())
	defer removeRoots(dirs)
	setObjectLayer(obj)
	if err := obj.MakeBucket(t.Context(), bucket, MakeBucketOptions{}); err != nil {
		t.Fatal(err)
	}
	put := func(name string, data []byte) {
		t.Helper()
		if _, err := obj.PutObject(t.Context(), bucket, name, mustGetPutObjReader(t, bytes.NewReader(data), int64(len(data)), "", ""), ObjectOptions{}); err != nil {
			t.Fatalf("put %s: %v", name, err)
		}
	}
	del := func(name string) {
		t.Helper()
		if _, err := obj.DeleteObject(t.Context(), bucket, name, ObjectOptions{DeletePrefix: true, DeletePrefixObject: true}); err != nil {
			t.Fatalf("delete %s: %v", name, err)
		}
	}
	put("k", bytes.Repeat([]byte("X"), 200*1024)) // not inline: a data directory
	put("k/child", []byte("c"))
	put("d/", nil)
	put("d/child", []byte("c"))

	del("k")
	if exists(t, obj, bucket, "k") || !exists(t, obj, bucket, "k/child") {
		t.Fatalf("after deleting k: k=%v k/child=%v, want false true", exists(t, obj, bucket, "k"), exists(t, obj, bucket, "k/child"))
	}
	entries, err := os.ReadDir(filepath.Join(dirs[0], bucket, "k"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "child" {
		t.Errorf("left in k/ on disk: %v, want child only", entries)
	}

	del(encodeDirObject("d/"))
	if exists(t, obj, bucket, "d/") || !exists(t, obj, bucket, "d/child") {
		t.Fatalf("after deleting d/: d/=%v d/child=%v, want false true", exists(t, obj, bucket, "d/"), exists(t, obj, bucket, "d/child"))
	}
}

// A directory that cannot be read may hold nested keys: the exact-object
// delete fails rather than delete the whole directory.
// See fork/notes/171-review14-nested-read-error.md.
func TestDeleteObjectKeepsNestedKeysOnReadError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a directory of mode 0300")
	}
	const bucket = "nested-rderr"
	obj, dirs, err := prepareErasure16(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer obj.Shutdown(t.Context())
	defer removeRoots(dirs)
	setObjectLayer(obj)
	if err := obj.MakeBucket(t.Context(), bucket, MakeBucketOptions{}); err != nil {
		t.Fatal(err)
	}
	putNested(t, obj, bucket, ObjectOptions{})

	// Mode 0300: readDir fails with EACCES, a rename of the directory
	// still works.
	for _, dir := range dirs {
		if err := os.Chmod(filepath.Join(dir, bucket, "k"), 0o300); err != nil {
			t.Fatal(err)
		}
	}
	_, delErr := obj.DeleteObject(t.Context(), bucket, "k", ObjectOptions{DeletePrefix: true, DeletePrefixObject: true})
	for _, dir := range dirs {
		_ = os.Chmod(filepath.Join(dir, bucket, "k"), 0o755)
	}
	if delErr == nil {
		t.Errorf("delete of an unreadable directory succeeded")
	}
	if !exists(t, obj, bucket, "k/child") {
		t.Errorf("k/child deleted with the unreadable directory k")
	}
}
