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

package replication

import "testing"

// TestFilterAndTagsAllMatch: an And filter with several tags selects an
// object only when the object carries every one of them, as in S3 and as
// lifecycle filters do; see fork/notes/155-replication-and-filter.md.
func TestFilterAndTagsAllMatch(t *testing.T) {
	and := Filter{And: And{Tags: []Tag{{Key: "env", Value: "prod"}, {Key: "class", Value: "public"}}}}
	single := Filter{Tag: Tag{Key: "env", Value: "prod"}}
	tests := []struct {
		name   string
		filter Filter
		tags   string
		want   bool
	}{
		{"and: both tags", and, "env=prod&class=public", true},
		{"and: both tags and more", and, "env=prod&class=public&team=web", true},
		{"and: one tag only", and, "env=prod", false},
		{"and: one tag right, one wrong", and, "env=prod&class=secret", false},
		{"and: no tags", and, "", false},
		{"single tag: match", single, "env=prod&class=secret", true},
		{"single tag: other value", single, "env=dev", false},
		{"no filter tags", Filter{Prefix: "logs/"}, "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := tc.filter
			if got := f.TestTags(tc.tags); got != tc.want {
				t.Errorf("TestTags(%q) = %v, want %v", tc.tags, got, tc.want)
			}
		})
	}
}

// TestReplicateAndFilter: FilterActionableRules leaves out a rule whose And
// filter the object meets only in part.
func TestReplicateAndFilter(t *testing.T) {
	cfg := Config{Rules: []Rule{{
		ID:          "public-prod",
		Status:      Enabled,
		Priority:    1,
		Filter:      Filter{And: And{Tags: []Tag{{Key: "env", Value: "prod"}, {Key: "class", Value: "public"}}}},
		Destination: Destination{Bucket: "dst", ARN: "arn:minio:replication::id:dst"},
	}}}
	for _, tc := range []struct {
		tags string
		want int
	}{
		{"env=prod&class=public", 1},
		{"env=prod&class=secret", 0},
	} {
		got := cfg.FilterActionableRules(ObjectOpts{Name: "doc.txt", UserTags: tc.tags})
		if len(got) != tc.want {
			t.Errorf("object tags %q: %d rules match, want %d", tc.tags, len(got), tc.want)
		}
	}
}
