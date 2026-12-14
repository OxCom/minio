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
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/minio/minio/internal/crypto"
	"github.com/minio/minio/internal/hash"
	xhttp "github.com/minio/minio/internal/http"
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

// An object without a modtime gets its part number checked too: the
// precondition check used to return before it and serve the whole object
// with 206 (fork/notes/159-review12-regressions.md).
func TestCheckPreconditionsPartNumberWithoutModTime(t *testing.T) {
	for _, mtime := range []time.Time{{}, time.Unix(0, 0)} {
		oi := gapParts(1, 3)
		oi.ModTime = mtime
		for _, c := range []struct {
			part   int
			refuse bool
		}{{part: 1}, {part: 2, refuse: true}, {part: 3}, {part: 5, refuse: true}} {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/bucket/object", nil)
			got := checkPreconditions(context.Background(), w, r, oi, ObjectOptions{PartNumber: c.part})
			if got != c.refuse {
				t.Fatalf("modtime %v, part %d: refused = %v, want %v", mtime, c.part, got, c.refuse)
			}
			if c.refuse && w.Code != http.StatusRequestedRangeNotSatisfiable {
				t.Fatalf("modtime %v, part %d: status %d, want %d", mtime, c.part, w.Code, http.StatusRequestedRangeNotSatisfiable)
			}
		}
	}
}

// NewGetObjectReader refuses a part number no part has. Before, a compressed
// object took the number as an index into its parts, which panicked for an
// encrypted one (fork/notes/159-review12-regressions.md).
func TestNewGetObjectReaderMissingPart(t *testing.T) {
	enableEncryption(t)
	defer resetCompressEncryption()

	compressed := map[string]string{
		ReservedMetadataPrefix + "compression": compressionAlgorithmV2,
		ReservedMetadataPrefix + "actual-size": "30",
	}
	encrypted := maps.Clone(compressed)
	r := httptest.NewRequest(http.MethodPut, "/bucket/object", nil)
	r.Header.Set(xhttp.AmzServerSideEncryption, xhttp.AmzEncryptionAES)
	hr, err := hash.NewReader(t.Context(), bytes.NewReader([]byte("x")), 1, "", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := EncryptRequest(hr, r, "bucket", "object", encrypted); err != nil {
		t.Fatal(err)
	}
	crypto.RemoveSensitiveEntries(encrypted)
	encrypted[crypto.MetaMultipart] = ""

	for name, meta := range map[string]map[string]string{"compressed": compressed, "encrypted and compressed": encrypted} {
		oi := ObjectInfo{
			Bucket:      "bucket",
			Name:        "object",
			Size:        100,
			ETag:        "deadbeef-2",
			UserDefined: meta,
			Parts: []ObjectPartInfo{
				{Number: 1, Size: 50, ActualSize: 10},
				{Number: 3, Size: 50, ActualSize: 20},
			},
		}
		for _, part := range []int{2, 5} {
			if _, _, _, err := NewGetObjectReader(nil, oi, ObjectOptions{PartNumber: part}, http.Header{}); !errors.Is(err, errInvalidRange) {
				t.Errorf("%s, part %d: err = %v, want %v", name, part, err, errInvalidRange)
			}
		}
		if _, _, _, err := NewGetObjectReader(nil, oi, ObjectOptions{PartNumber: 3}, http.Header{}); err != nil {
			t.Errorf("%s, part 3: err = %v, want none", name, err)
		}
	}
}
