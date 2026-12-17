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
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"

	"github.com/minio/minio/internal/auth"
	xhttp "github.com/minio/minio/internal/http"
)

// unsignedTestHeaders are x-amz-* headers that change what a PUT does; each
// one added after signing must be refused.
var unsignedTestHeaders = map[string]string{
	xhttp.AmzCopySource:           "/bucket/victim",
	xhttp.AmzCopySourceRange:      "bytes=0-1",
	xhttp.AmzMetadataDirective:    "REPLACE",
	xhttp.AmzObjectTagging:        "a=b",
	xhttp.AmzStorageClass:         "REDUCED_REDUNDANCY",
	xhttp.AmzObjectLockMode:       "COMPLIANCE",
	xhttp.AmzServerSideEncryption: xhttp.AmzEncryptionAES,
	"X-Amz-Meta-Added":            "x",
}

// TestUnsignedAmzHeadersOnEverySignaturePath: on the presigned, the
// Authorization-header and the streaming path, a request that verifies
// without an added x-amz-* header is refused with it, and verifies again
// when the header is part of the signature.
func TestUnsignedAmzHeadersOnEverySignaturePath(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	obj, fsDir, err := prepareFS(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(fsDir)
	if err = newTestConfig(globalMinioDefaultRegion, obj); err != nil {
		t.Fatal(err)
	}
	cred := globalActiveCred
	region := globalSite.Region()
	const target = "http://127.0.0.1:9000/bucket/object"

	presigned := func(t *testing.T, add map[string]string) APIErrorCode {
		req, err := newTestRequest(http.MethodPut, target, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err = preSignV4(req, cred.AccessKey, cred.SecretKey, 600); err != nil {
			t.Fatal(err)
		}
		for k, v := range add {
			req.Header.Set(k, v)
		}
		if err = req.ParseForm(); err != nil {
			t.Fatal(err)
		}
		first := doesPresignedSignatureMatch(getContentSha256Cksum(req, serviceS3), req, region, serviceS3)
		// A handler may verify the same request again (CopyObject checks
		// the destination and the source): the answer must not change.
		if again := doesPresignedSignatureMatch(getContentSha256Cksum(req, serviceS3), req, region, serviceS3); again != first {
			t.Errorf("presigned: second verification %s, first %s", niceError(again), niceError(first))
		}
		return first
	}
	headerSigned := func(t *testing.T, signed, add map[string]string) APIErrorCode {
		req, err := newTestSignedRequestV4(http.MethodPut, target, 0, nil, cred.AccessKey, cred.SecretKey, signed)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range add {
			req.Header.Set(k, v)
		}
		return doesSignatureMatch(getContentSha256Cksum(req, serviceS3), req, region, serviceS3)
	}
	streaming := func(t *testing.T, signed, add map[string]string) APIErrorCode {
		payload := []byte("streaming payload")
		req, err := newTestStreamingRequest(http.MethodPut, target, int64(len(payload)), 8, bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range signed {
			req.Header.Set(k, v)
		}
		if _, err = signStreamingRequest(req, cred.AccessKey, cred.SecretKey, UTCNow()); err != nil {
			t.Fatal(err)
		}
		for k, v := range add {
			req.Header.Set(k, v)
		}
		_, _, _, _, errCode := calculateSeedSignature(req, false)
		return errCode
	}

	if got := presigned(t, nil); got != ErrNone {
		t.Fatalf("presigned control: %s", niceError(got))
	}
	if got := headerSigned(t, nil, nil); got != ErrNone {
		t.Fatalf("header-signed control: %s", niceError(got))
	}
	if got := streaming(t, nil, nil); got != ErrNone {
		t.Fatalf("streaming control: %s", niceError(got))
	}
	for k, v := range unsignedTestHeaders {
		add := map[string]string{k: v}
		if got := presigned(t, add); got != ErrUnsignedHeaders {
			t.Errorf("presigned + unsigned %s: %s, want %s", k, niceError(got), niceError(ErrUnsignedHeaders))
		}
		if got := headerSigned(t, nil, add); got != ErrUnsignedHeaders {
			t.Errorf("header-signed + unsigned %s: %s, want %s", k, niceError(got), niceError(ErrUnsignedHeaders))
		}
		if got := headerSigned(t, add, nil); got != ErrNone {
			t.Errorf("header-signed with %s signed: %s", k, niceError(got))
		}
		if got := streaming(t, nil, add); got != ErrUnsignedHeaders {
			t.Errorf("streaming + unsigned %s: %s, want %s", k, niceError(got), niceError(ErrUnsignedHeaders))
		}
		if got := streaming(t, add, nil); got != ErrNone {
			t.Errorf("streaming with %s signed: %s", k, niceError(got))
		}
	}

	// A bad signature keeps its own error: the new check runs only on
	// requests whose signature matched (header and streaming paths).
	req, err := newTestSignedRequestV4(http.MethodPut, target, 0, nil, cred.AccessKey, "wrong-secret-key", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(xhttp.AmzCopySource, "/bucket/victim")
	if got := doesSignatureMatch(getContentSha256Cksum(req, serviceS3), req, region, serviceS3); got != ErrSignatureDoesNotMatch {
		t.Errorf("bad signature + unsigned header: %s, want %s", niceError(got), niceError(ErrSignatureDoesNotMatch))
	}
}

// TestPresignedUploadURLCannotCopy reproduces the reported attack through
// the router: a presigned PUT or UploadPart URL, or a header-signed PUT
// replayed, with an added x-amz-copy-source, must not copy anything.
func TestPresignedUploadURLCannotCopy(t *testing.T) {
	defer DetectTestLeak(t)()
	// CopyObjectPart before PutObjectPart and CopyObject before PutObject:
	// the router tries routes in this order.
	ExecExtendedObjectLayerAPITest(t, testPresignedUploadURLCannotCopy,
		[]string{"CopyObjectPart", "PutObjectPart", "CopyObject", "PutObject"})
}

func testPresignedUploadURLCannotCopy(obj ObjectLayer, instanceType, bucketName string, apiRouter http.Handler,
	credentials auth.Credentials, t *testing.T,
) {
	ctx := context.Background()
	secret := []byte("the victim's private bytes")
	put := func(bucket, object string) {
		if _, err := obj.PutObject(ctx, bucket, object, mustGetPutObjReader(t, bytes.NewReader(secret),
			int64(len(secret)), "", ""), ObjectOptions{}); err != nil {
			t.Fatalf("%s: writing %s/%s: %v", instanceType, bucket, object, err)
		}
	}
	put(bucketName, "victim")
	otherBucket := getRandomBucketName()
	if err := obj.MakeBucket(ctx, otherBucket, MakeBucketOptions{}); err != nil {
		t.Fatalf("%s: %v", instanceType, err)
	}
	put(otherBucket, "secret")

	serve := func(req *http.Request) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		apiRouter.ServeHTTP(rec, req)
		return rec
	}
	refused := func(name string, rec *httptest.ResponseRecorder) {
		t.Helper()
		if rec.Code != http.StatusBadRequest || !bytes.Contains(rec.Body.Bytes(), []byte("were not signed")) {
			t.Errorf("%s: %s: HTTP %d %s, want 400 unsigned headers", instanceType, name, rec.Code, rec.Body.String())
		}
	}
	absent := func(name, object string) {
		t.Helper()
		if _, err := obj.GetObjectInfo(ctx, bucketName, object, ObjectOptions{}); err == nil {
			t.Errorf("%s: %s: %s was written", instanceType, name, object)
		}
	}
	presign := func(method, target string, body []byte) *http.Request {
		req, err := newTestRequest(method, target, int64(len(body)), bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if err = preSignV4(req, credentials.AccessKey, credentials.SecretKey, 600); err != nil {
			t.Fatal(err)
		}
		return req
	}

	// Presigned PUT, empty body, copy source in the same and in another
	// bucket (CVE-2026-97731).
	for _, source := range []string{"/" + bucketName + "/victim", "/" + otherBucket + "/secret"} {
		req := presign(http.MethodPut, getPutObjectURL("", bucketName, "attacker"), nil)
		req.Header.Set(xhttp.AmzCopySource, url.QueryEscape(source))
		refused("presigned PUT from "+source, serve(req))
		absent("presigned PUT from "+source, "attacker")
	}

	// Presigned UploadPart URL (CVE-2026-122267), with and without a range.
	upload, err := obj.NewMultipartUpload(ctx, bucketName, "attacker-mp", ObjectOptions{})
	if err != nil {
		t.Fatalf("%s: %v", instanceType, err)
	}
	for _, withRange := range []bool{false, true} {
		req := presign(http.MethodPut, getPutObjectPartURL("", bucketName, "attacker-mp", upload.UploadID, "1"), nil)
		req.Header.Set(xhttp.AmzCopySource, url.QueryEscape("/"+bucketName+"/victim"))
		if withRange {
			req.Header.Set(xhttp.AmzCopySourceRange, "bytes=0-4")
		}
		refused("presigned UploadPart", serve(req))
	}
	parts, err := obj.ListObjectParts(ctx, bucketName, "attacker-mp", upload.UploadID, 0, 10, ObjectOptions{})
	if err != nil || len(parts.Parts) != 0 {
		t.Errorf("%s: presigned UploadPart wrote parts %v (%v)", instanceType, parts.Parts, err)
	}

	// A header-signed PUT replayed with an added copy source.
	req, err := newTestSignedRequestV4(http.MethodPut, getPutObjectURL("", bucketName, "replayed"), 0, nil,
		credentials.AccessKey, credentials.SecretKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(xhttp.AmzCopySource, url.QueryEscape("/"+bucketName+"/victim"))
	refused("header-signed PUT replayed", serve(req))
	absent("header-signed PUT replayed", "replayed")

	// Controls. The presigned URL stores what it was given.
	upload1 := []byte("what the URL was signed for")
	if rec := serve(presign(http.MethodPut, getPutObjectURL("", bucketName, "attacker"), upload1)); rec.Code != http.StatusOK {
		t.Fatalf("%s: control presigned PUT: HTTP %d %s", instanceType, rec.Code, rec.Body.String())
	}
	r, err := obj.GetObjectNInfo(ctx, bucketName, "attacker", nil, nil, ObjectOptions{})
	if err != nil {
		t.Fatalf("%s: %v", instanceType, err)
	}
	stored, err := io.ReadAll(r)
	r.Close()
	if err != nil || !bytes.Equal(stored, upload1) {
		t.Errorf("%s: control presigned PUT stored %q (%v)", instanceType, stored, err)
	}
	// A copy with its copy source signed still copies.
	req, err = newTestSignedRequestV4(http.MethodPut, getCopyObjectURL("", bucketName, "copied"), 0, nil,
		credentials.AccessKey, credentials.SecretKey,
		map[string]string{xhttp.AmzCopySource: url.QueryEscape("/" + bucketName + "/victim")})
	if err != nil {
		t.Fatal(err)
	}
	if rec := serve(req); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("CopyObjectResult")) {
		t.Errorf("%s: control signed CopyObject: HTTP %d %s", instanceType, rec.Code, rec.Body.String())
	}
}
