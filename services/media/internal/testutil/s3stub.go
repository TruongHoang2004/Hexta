// Package testutil holds test-only helpers. It is imported by tests only and never by the media binary.
package testutil

import (
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
)

// S3Stub is a minimal path-style S3 server (PUT, GET, HEAD, DELETE, ListObjectsV2) for one bucket. It does not
// verify signatures; it records whether requests and presigned URLs carry one.
type S3Stub struct {
	Bucket  string
	Server  *httptest.Server
	mu      sync.Mutex
	objects map[string]StubObject
	// failDeletes simulates a storage outage for DELETE.
	failDeletes bool
	// Unsigned counts requests without SigV4 authorization (header or presigned query).
	Unsigned int
}

type StubObject struct {
	Body        []byte
	ContentType string
}

func NewS3Stub(t *testing.T, bucket string) *S3Stub {
	s := &S3Stub{Bucket: bucket, objects: map[string]StubObject{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Server.Close)
	return s
}

func (s *S3Stub) Objects() map[string]StubObject {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]StubObject, len(s.objects))
	for k, v := range s.objects {
		out[k] = v
	}
	return out
}

func (s *S3Stub) Keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys := make([]string, 0, len(s.objects))
	for k := range s.objects {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// FailDeletes makes DELETE requests fail with 500 until it is called with false.
func (s *S3Stub) FailDeletes(fail bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failDeletes = fail
}

func (s *S3Stub) PutObject(key string, body []byte, contentType string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objects[key] = StubObject{Body: body, ContentType: contentType}
}

type listResult struct {
	XMLName     xml.Name `xml:"ListBucketResult"`
	Name        string   `xml:"Name"`
	Prefix      string   `xml:"Prefix"`
	KeyCount    int      `xml:"KeyCount"`
	IsTruncated bool     `xml:"IsTruncated"`
	Contents    []struct {
		Key  string `xml:"Key"`
		Size int    `xml:"Size"`
	} `xml:"Contents"`
}

func (s *S3Stub) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" && r.URL.Query().Get("X-Amz-Signature") == "" {
		s.mu.Lock()
		s.Unsigned++
		s.mu.Unlock()
		http.Error(w, "unsigned", http.StatusForbidden)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	bucket, key, _ := strings.Cut(path, "/")
	if bucket != s.Bucket {
		http.Error(w, "<Error><Code>NoSuchBucket</Code></Error>", http.StatusNotFound)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case key == "" && r.Method == http.MethodGet:
		prefix := r.URL.Query().Get("prefix")
		res := listResult{Name: bucket, Prefix: prefix}
		keys := make([]string, 0)
		for k := range s.objects {
			if strings.HasPrefix(k, prefix) {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			res.Contents = append(res.Contents, struct {
				Key  string `xml:"Key"`
				Size int    `xml:"Size"`
			}{k, len(s.objects[k].Body)})
		}
		res.KeyCount = len(keys)
		w.Header().Set("Content-Type", "application/xml")
		_ = xml.NewEncoder(w).Encode(res)
	case r.Method == http.MethodPut:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "read", http.StatusBadRequest)
			return
		}
		s.objects[key] = StubObject{Body: body, ContentType: r.Header.Get("Content-Type")}
		w.Header().Set("ETag", `"stub"`)
	case r.Method == http.MethodGet || r.Method == http.MethodHead:
		o, ok := s.objects[key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			if r.Method == http.MethodGet {
				_, _ = w.Write([]byte("<Error><Code>NoSuchKey</Code></Error>"))
			}
			return
		}
		ct := o.ContentType
		if v := r.URL.Query().Get("response-content-type"); v != "" {
			ct = v
		}
		w.Header().Set("Content-Type", ct)
		if v := r.URL.Query().Get("response-content-disposition"); v != "" {
			w.Header().Set("Content-Disposition", v)
		}
		w.Header().Set("Content-Length", itoa(len(o.Body)))
		w.Header().Set("ETag", `"stub"`)
		if r.Method == http.MethodGet {
			_, _ = w.Write(o.Body)
		}
	case r.Method == http.MethodDelete:
		if s.failDeletes {
			http.Error(w, "<Error><Code>InternalError</Code></Error>", http.StatusInternalServerError)
			return
		}
		delete(s.objects, key)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "unsupported", http.StatusMethodNotAllowed)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
