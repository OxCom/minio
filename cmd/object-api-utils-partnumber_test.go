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
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// gapParts is a completed multipart object whose part numbers have gaps.
func gapParts(numbers ...int) ObjectInfo {
	oi := ObjectInfo{ModTime: time.Now()}
	for i, n := range numbers {
		size := int64(10 * (i + 1))
		oi.Parts = append(oi.Parts, ObjectPartInfo{Number: n, Size: size, ActualSize: size})
		oi.Size += size
	}
	return oi
}

// A part is found by its number, not by its position in the parts list.
func TestPartNumberToRangeSpecByNumber(t *testing.T) {
	oi := gapParts(1, 3, 5) // sizes 10, 20, 30
	cases := []struct {
		part       int
		start, end int64
		found      bool
	}{
		{part: 1, start: 0, end: 9, found: true},
		{part: 3, start: 10, end: 29, found: true},
		{part: 5, start: 30, end: 59, found: true},
		{part: 2},
		{part: 4},
		{part: 6},
	}
	for _, c := range cases {
		rs := partNumberToRangeSpec(oi, c.part)
		if !c.found {
			if rs != nil {
				t.Errorf("part %d: want no range, got %d-%d", c.part, rs.Start, rs.End)
			}
			continue
		}
		if rs == nil {
			t.Errorf("part %d: want %d-%d, got no range", c.part, c.start, c.end)
			continue
		}
		if rs.Start != c.start || rs.End != c.end {
			t.Errorf("part %d: want %d-%d, got %d-%d", c.part, c.start, c.end, rs.Start, rs.End)
		}
	}
}

// partNumber=1 is refused when the object has parts and none of them is
// part 1, as any other missing part number is.
func TestCheckPreconditionsPartOneMissing(t *testing.T) {
	cases := []struct {
		name   string
		oi     ObjectInfo
		part   int
		refuse bool
	}{
		{name: "numbering starts at 2", oi: gapParts(2, 3), part: 1, refuse: true},
		{name: "part 1 present", oi: gapParts(1, 3), part: 1},
		{name: "single part object", oi: gapParts(1), part: 1},
		{name: "no parts", oi: ObjectInfo{ModTime: time.Now()}, part: 1},
		{name: "missing part 2", oi: gapParts(1, 3), part: 2, refuse: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/bucket/object", nil)
			got := checkPreconditions(context.Background(), w, r, c.oi, ObjectOptions{PartNumber: c.part})
			if got != c.refuse {
				t.Fatalf("refused = %v, want %v (status %d)", got, c.refuse, w.Code)
			}
			if c.refuse && w.Code != http.StatusRequestedRangeNotSatisfiable {
				t.Fatalf("status %d, want %d", w.Code, http.StatusRequestedRangeNotSatisfiable)
			}
		})
	}
}
