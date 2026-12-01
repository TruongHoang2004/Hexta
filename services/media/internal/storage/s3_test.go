package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/media/internal/testutil"
)

func newStubStore(t *testing.T) (*S3, *testutil.S3Stub) {
	stub := testutil.NewS3Stub(t, "media-test")
	s, err := New(Config{Endpoint: stub.Server.URL, AccessKey: "test-access", SecretKey: "test-secret-key", Bucket: "media-test"})
	if err != nil {
		t.Fatal(err)
	}
	return s, stub
}

func TestConfigAndEndpoint(t *testing.T) {
	if _, err := New(Config{Endpoint: "https://x", AccessKey: "a", Bucket: "b"}); err == nil {
		t.Fatal("incomplete configuration accepted")
	}
	if R2Endpoint("abc123") != "https://abc123.r2.cloudflarestorage.com" {
		t.Fatal("r2 endpoint")
	}
}

func TestPutGetHeadDeletePrefix(t *testing.T) {
	s, stub := newStubStore(t)
	ctx := context.Background()
	for _, key := range []string{"t/a/2026/12/o1/full.jpg", "t/a/2026/12/o1/thumb.jpg", "t/a/2026/12/o2/full.jpg"} {
		if err := s.Put(ctx, key, "image/jpeg", bytes.NewReader([]byte("data:"+key)), int64(len("data:"+key))); err != nil {
			t.Fatal(err)
		}
	}
	if size, err := s.Head(ctx, "t/a/2026/12/o1/full.jpg"); err != nil || size != int64(len("data:t/a/2026/12/o1/full.jpg")) {
		t.Fatal("head", size, err)
	}
	if _, err := s.Head(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatal("missing head", err)
	}
	body, err := s.Get(ctx, "t/a/2026/12/o1/thumb.jpg")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(body)
	body.Close()
	if string(data) != "data:t/a/2026/12/o1/thumb.jpg" {
		t.Fatal("get", string(data))
	}
	if err := s.DeletePrefix(ctx, "t/a/2026/12/o1"); err == nil {
		t.Fatal("prefix without trailing slash must be refused")
	}
	if err := s.DeletePrefix(ctx, "t/a/2026/12/o1/"); err != nil {
		t.Fatal(err)
	}
	if keys := stub.Keys(); len(keys) != 1 || keys[0] != "t/a/2026/12/o2/full.jpg" {
		t.Fatal("prefix delete", keys)
	}
	if stub.Unsigned != 0 {
		t.Fatal("unsigned requests")
	}
}

func TestPresignedURLs(t *testing.T) {
	s, stub := newStubStore(t)
	ctx := context.Background()
	stub.PutObject("t/a/2026/12/o1/original.pdf", []byte("%PDF-1.4"), "application/pdf")
	raw, err := s.PresignGet(ctx, "t/a/2026/12/o1/original.pdf", 10*time.Minute, GetOptions{ContentType: "application/pdf", Attachment: true, Filename: "hóa đơn.pdf"})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	if u.Query().Get("X-Amz-Expires") != "600" || u.Query().Get("X-Amz-Signature") == "" {
		t.Fatal("presign query", u.RawQuery)
	}
	resp, err := http.Get(raw)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if cd := resp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment") || !strings.Contains(cd, "filename*=utf-8''h%C3%B3a%20%C4%91%C6%A1n.pdf") {
		t.Fatal("disposition", cd)
	}
	if ContentDisposition("") != "attachment" {
		t.Fatal("bare attachment")
	}

	putURL, headers, err := s.PresignPut(ctx, "t/a/2026/12/o2/original.upload", "video/mp4", 4, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if headers["Content-Type"] != "video/mp4" || headers["Host"] != "" || headers["Content-Length"] != "" {
		t.Fatal("put headers", headers)
	}
	pu, _ := url.Parse(putURL)
	if !strings.Contains(pu.Query().Get("X-Amz-SignedHeaders"), "content-length") {
		t.Fatal("the declared size must be signed", pu.Query().Get("X-Amz-SignedHeaders"))
	}
	req, _ := http.NewRequest(http.MethodPut, putURL, strings.NewReader("abcd"))
	req.Header.Set("Content-Type", "video/mp4")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatal("presigned put", err)
	}
	resp.Body.Close()
	if string(stub.Objects()["t/a/2026/12/o2/original.upload"].Body) != "abcd" {
		t.Fatal("uploaded body")
	}
}
