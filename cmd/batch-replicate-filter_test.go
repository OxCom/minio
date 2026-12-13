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
	"testing"
	"time"
)

// TestBatchReplicateRemoteFilterSelects: for a remote source, the tag and
// metadata filters of a batch replicate job select the objects to copy, as
// they do for a local source; see fork/notes/154-batch-remote-filter.md.
func TestBatchReplicateRemoteFilterSelects(t *testing.T) {
	byTag := BatchReplicateFilter{Tags: []BatchJobKV{{Key: "class", Value: "public"}}}
	byMeta := BatchReplicateFilter{Metadata: []BatchJobKV{{Key: "x-amz-meta-team", Value: "web*"}}}
	now := time.Now()

	tests := []struct {
		name   string
		filter BatchReplicateFilter
		oi     ObjectInfo
		skip   bool
	}{
		{"tag matches", byTag, ObjectInfo{ModTime: now, UserTags: "class=public"}, false},
		{"tag differs", byTag, ObjectInfo{ModTime: now, UserTags: "class=secret"}, true},
		{"no tags", byTag, ObjectInfo{ModTime: now}, true},
		{"metadata matches", byMeta, ObjectInfo{ModTime: now, UserDefined: map[string]string{"x-amz-meta-team": "webshop"}}, false},
		{"metadata differs", byMeta, ObjectInfo{ModTime: now, UserDefined: map[string]string{"x-amz-meta-team": "payroll"}}, true},
		{"no metadata", byMeta, ObjectInfo{ModTime: now, UserDefined: map[string]string{}}, true},
		{"no filter", BatchReplicateFilter{}, ObjectInfo{ModTime: now, UserTags: "class=secret"}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := &BatchJobReplicateV1{Flags: BatchJobReplicateFlags{Filter: tc.filter}}
			if got := r.skipRemoteObject(tc.oi); got != tc.skip {
				t.Errorf("skip = %v, want %v", got, tc.skip)
			}
		})
	}
}
