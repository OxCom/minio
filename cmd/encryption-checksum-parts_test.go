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
	"crypto/md5"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/minio/minio/internal/crypto"
	"github.com/minio/minio/internal/hash"
	xhttp "github.com/minio/minio/internal/http"
)

// The checksum of an SSE-C part is found by its number when the part
// numbers have gaps; see fork/notes/160-review12-gaps.md.
func TestDecryptChecksumsSSECPartGaps(t *testing.T) {
	const bucket, object = "bucket", "ssec-gaps"
	key := bytes.Repeat([]byte("k"), 32)
	keyMD5 := md5.Sum(key)
	h := http.Header{}
	h.Set(xhttp.AmzServerSideEncryptionCustomerAlgorithm, "AES256")
	h.Set(xhttp.AmzServerSideEncryptionCustomerKey, base64.StdEncoding.EncodeToString(key))
	h.Set(xhttp.AmzServerSideEncryptionCustomerKeyMD5, base64.StdEncoding.EncodeToString(keyMD5[:]))

	meta := map[string]string{}
	r := httptest.NewRequest(http.MethodPut, "/"+bucket+"/"+object, nil)
	r.Header = h.Clone()
	hr, err := hash.NewReader(t.Context(), bytes.NewReader([]byte("x")), 1, "", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	_, objectKey, err := EncryptRequest(hr, r, bucket, object, meta)
	if err != nil {
		t.Fatal(err)
	}
	crypto.RemoveSensitiveEntries(meta)

	// Part checksums are stored in the order of the parts: 1, 3, 5.
	sums := map[int]*hash.Checksum{
		1: hash.NewChecksumFromData(hash.ChecksumCRC32, []byte("part one")),
		3: hash.NewChecksumFromData(hash.ChecksumCRC32, []byte("part three")),
		5: hash.NewChecksumFromData(hash.ChecksumCRC32, []byte("part five")),
	}
	var combined []byte
	for _, n := range []int{1, 3, 5} {
		combined = append(combined, sums[n].Raw...)
	}
	typ := hash.ChecksumCRC32 | hash.ChecksumMultipart | hash.ChecksumIncludesMultipart
	blob := hash.NewChecksumFromData(typ, combined).AppendTo(nil, combined)

	oi := ObjectInfo{
		Bucket:      bucket,
		Name:        object,
		UserDefined: meta,
		Checksum:    metadataEncrypter(objectKey)("object-checksum", blob),
		Parts: []ObjectPartInfo{
			{Number: 1, Size: 10, ActualSize: 10},
			{Number: 3, Size: 20, ActualSize: 20},
			{Number: 5, Size: 30, ActualSize: 30},
		},
	}
	for _, n := range []int{1, 3, 5} {
		cs, _ := oi.decryptChecksums(n, h)
		if got, want := cs[hash.ChecksumCRC32.String()], sums[n].Encoded; got != want {
			t.Errorf("part %d: checksum %q, want %q", n, got, want)
		}
	}
	for _, n := range []int{2, 4, 6} {
		if cs, _ := oi.decryptChecksums(n, h); len(cs) != 0 {
			t.Errorf("part %d has no checksum, got %v", n, cs)
		}
	}
}
