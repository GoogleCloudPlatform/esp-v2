// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package apigw_dataplane_payloads_test verifies API Gateway data-plane
// request body handling, including malformed JSON, oversized payloads,
// truncated chunked transfers, content-type mismatches, and gzip bodies.
package apigw_dataplane_payloads_test

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/GoogleCloudPlatform/esp-v2/src/go/util"
	"github.com/GoogleCloudPlatform/esp-v2/tests/env"
	"github.com/GoogleCloudPlatform/esp-v2/tests/env/platform"
	"github.com/GoogleCloudPlatform/esp-v2/tests/utils"

	confpb "google.golang.org/genproto/googleapis/api/serviceconfig"
)

var sharedEnv *env.TestEnv

// TestMain runs the test suite and tears down the shared test environment.
func TestMain(m *testing.M) {
	code := m.Run()
	if sharedEnv != nil {
		sharedEnv.TearDown(nil)
	}
	os.Exit(code)
}

// TestMalformedJSONPayload verifies that malformed JSON bodies are rejected
// with HTTP 400 while valid JSON succeeds with HTTP 200.
func TestMalformedJSONPayload(t *testing.T) {
	s := setupDataplanePayloadsEnv(t)
	targetURL := s.ListenerURL("/v1/shelves")

	tests := []struct {
		name       string
		reqBody    string
		wantStatus int
		wantJSON   string
	}{
		{
			name:       "malformed_unclosed_json",
			reqBody:    `{"theme": "Kids"`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "valid_json",
			reqBody:    `{"id": 901, "theme": "Kids"}`,
			wantStatus: http.StatusOK,
			wantJSON:   `{"id":"901","theme":"Kids"}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, status, body, err := utils.DoHTTP(t.Context(), targetURL, http.MethodPost, tc.reqBody, map[string]string{
				"Content-Type": "application/json",
			})
			if err != nil || status != tc.wantStatus {
				t.Fatalf("POST /v1/shelves (%s) status = %d, err = %v, want %d (body: %q)", tc.name, status, err, tc.wantStatus, body)
			}
			if tc.wantJSON != "" {
				if err := util.JsonEqual(tc.wantJSON, body); err != nil {
					t.Errorf("POST /v1/shelves (%s) JSON mismatch (got %q, want %q):\n%v", tc.name, body, tc.wantJSON, err)
				}
			}
		})
	}
}

// TestPayloadExceedingLimits verifies that a JSON request body exceeding the
// 4 MiB gRPC max receive message size limit of GrpcBookstoreSidecar is
// rejected cleanly without crashing the proxy.
func TestPayloadExceedingLimits(t *testing.T) {
	s := setupDataplanePayloadsEnv(t)
	targetURL := s.ListenerURL("/v1/shelves")

	const (
		payloadSize = 5 * 1024 * 1024
		prefix      = `{"theme":"`
		suffix      = `"}`
	)
	reader := &repeatingJSONReader{
		prefix: prefix,
		suffix: suffix,
		padLen: payloadSize - int64(len(prefix)) - int64(len(suffix)),
	}

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, targetURL, reader)
	if err != nil {
		t.Fatalf("http.NewRequestWithContext(POST %q) failed: %v", targetURL, err)
	}
	req.ContentLength = reader.totalLen()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Expect", "100-continue")

	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		t.Fatalf("POST /v1/shelves (5 MiB payload) failed: %v", err)
	}
	defer resp.Body.Close()
	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading response body for 5 MiB POST /v1/shelves failed: %v", err)
	}
	body := string(bodyBytes)

	// A ~5 MiB JSON body exceeds GrpcBookstoreSidecar's default 4 MiB gRPC
	// MaxRecvMsgSize (codes.ResourceExhausted -> HTTP 429 Too Many
	// Requests) or triggers Envoy's transcoder buffer limit (HTTP 413
	// Payload Too Large).
	if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("POST /v1/shelves (5 MiB payload) status = %d, want %d or %d (body: %q)", resp.StatusCode, http.StatusTooManyRequests, http.StatusRequestEntityTooLarge, body)
	}
	if resp.StatusCode == http.StatusTooManyRequests && !strings.Contains(body, "received message larger than max") {
		t.Errorf("POST /v1/shelves (5 MiB payload) 429 body = %q, want substring %q", body, "received message larger than max")
	}
}

// TestTruncatedChunkedBody verifies that a truncated chunked request closed
// via half-close (FIN) is handled cleanly by Envoy and does not impair proxy
// health for subsequent requests.
func TestTruncatedChunkedBody(t *testing.T) {
	s := setupDataplanePayloadsEnv(t)
	addr := s.ListenerAddr()

	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatalf("DialContext(tcp, %q) failed: %v", addr, err)
	}
	defer conn.Close()

	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatalf("conn.SetDeadline failed: %v", err)
	}
	partialChunkedReq := fmt.Sprintf("POST /v1/shelves HTTP/1.1\r\n"+
		"Host: %s\r\n"+
		"Connection: close\r\n"+
		"Transfer-Encoding: chunked\r\n"+
		"Content-Type: application/json\r\n"+
		"\r\n"+
		"10\r\n"+
		"{\"partial_data\":\r\n", addr)
	if _, err := conn.Write([]byte(partialChunkedReq)); err != nil {
		t.Fatalf("conn.Write(partial chunked request) failed: %v", err)
	}
	tcpConn, ok := conn.(*net.TCPConn)
	if !ok {
		t.Fatalf("DialContext(tcp, %q) returned %T, want *net.TCPConn", addr, conn)
	}
	if err := tcpConn.CloseWrite(); err != nil {
		t.Fatalf("tcpConn.CloseWrite() failed: %v", err)
	}
	rawResp, readErr := io.ReadAll(conn)
	if readErr != nil {
		t.Errorf("io.ReadAll(truncated chunked conn) failed: %v (partial response: %q)", readErr, string(rawResp))
	}
	if len(rawResp) > 0 && !strings.HasPrefix(string(rawResp), "HTTP/1.1 4") {
		t.Errorf("truncated chunked response = %q, want clean EOF or HTTP 4xx error", string(rawResp))
	}
	if err := conn.Close(); err != nil {
		t.Errorf("conn.Close() failed: %v", err)
	}

	// Verify proxy remains healthy and processes subsequent requests
	// normally.
	targetURL := s.ListenerURL("/v1/shelves")
	_, status, body, err := utils.DoHTTP(t.Context(), targetURL, http.MethodPost, `{"id": 902, "theme": "Subsequent"}`, map[string]string{
		"Content-Type": "application/json",
	})
	if err != nil || status != http.StatusOK {
		t.Fatalf("subsequent POST /v1/shelves status = %d, err = %v, want %d (body: %q)", status, err, http.StatusOK, body)
	}
	want := `{"id":"902","theme":"Subsequent"}`
	if err := util.JsonEqual(want, body); err != nil {
		t.Errorf("subsequent POST /v1/shelves JSON mismatch (got %q, want %q):\n%v", body, want, err)
	}
}

// TestContentTypeMismatch verifies that raw binary payloads declared as
// application/json are rejected with HTTP 400.
func TestContentTypeMismatch(t *testing.T) {
	s := setupDataplanePayloadsEnv(t)
	targetURL := s.ListenerURL("/v1/shelves")
	rawBinary := string([]byte{0x00, 0xFF, 0xFE, 0xFD, 0x12, 0x34, 0x56, 0x78})

	_, status, body, err := utils.DoHTTP(t.Context(), targetURL, http.MethodPost, rawBinary, map[string]string{
		"Content-Type": "application/json",
	})
	if err != nil || status != http.StatusBadRequest {
		t.Errorf("POST /v1/shelves (raw binary with application/json) status = %d, err = %v, want %d (body: %q)", status, err, http.StatusBadRequest, body)
	}
}

// TestGzipCompressedRequestBody verifies that gzip-compressed JSON bodies sent
// to gRPC transcoding are rejected with HTTP 400.
func TestGzipCompressedRequestBody(t *testing.T) {
	s := setupDataplanePayloadsEnv(t)
	targetURL := s.ListenerURL("/v1/shelves")

	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	if _, err := gw.Write([]byte(`{"theme": "Kids"}`)); err != nil {
		t.Fatalf("gzip.Writer.Write failed: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("gzip.Writer.Close failed: %v", err)
	}

	_, status, body, err := utils.DoHTTP(t.Context(), targetURL, http.MethodPost, buf.String(), map[string]string{
		"Content-Type":     "application/json",
		"Content-Encoding": "gzip",
	})
	if err != nil || status != http.StatusBadRequest {
		t.Errorf("POST /v1/shelves (gzip body) status = %d, err = %v, want %d (body: %q)", status, err, http.StatusBadRequest, body)
	}
}

func setupDataplanePayloadsEnv(t *testing.T) *env.TestEnv {
	t.Helper()
	if sharedEnv != nil {
		return sharedEnv
	}

	s := env.NewTestEnv(platform.TestAPIGWDataplanePayloads, platform.GrpcBookstoreSidecar)
	s.ServiceControlServer.SetDiscardRequests(true)
	s.OverrideAuthentication(&confpb.Authentication{})
	s.OverrideUsage(&confpb.Usage{
		Rules: []*confpb.UsageRule{
			{
				Selector:               "endpoints.examples.bookstore.Bookstore.CreateShelf",
				AllowUnregisteredCalls: true,
			},
		},
	})

	if err := s.Setup(utils.CommonArgs()); err != nil {
		s.TearDown(t)
		t.Fatalf("s.Setup(dataplane payloads env) failed: %v", err)
	}
	sharedEnv = s
	return sharedEnv
}

// repeatingJSONReader streams `prefix` + `padLen` copies of `'a'` + `suffix`
// without allocating the full payload in memory.
type repeatingJSONReader struct {
	prefix string
	suffix string
	padLen int64
	offset int64
}

func (r *repeatingJSONReader) totalLen() int64 {
	return int64(len(r.prefix)) + r.padLen + int64(len(r.suffix))
}

func (r *repeatingJSONReader) Read(p []byte) (int, error) {
	total := r.totalLen()
	if r.offset >= total {
		return 0, io.EOF
	}
	n := 0
	prefixEnd := int64(len(r.prefix))
	padEnd := prefixEnd + r.padLen
	for len(p) > 0 && r.offset < total {
		switch {
		case r.offset < prefixEnd:
			copied := copy(p, r.prefix[r.offset:])
			r.offset += int64(copied)
			p = p[copied:]
			n += copied
		case r.offset < padEnd:
			rem := padEnd - r.offset
			chunk := len(p)
			if int64(chunk) > rem {
				chunk = int(rem)
			}
			for i := 0; i < chunk; i++ {
				p[i] = 'a'
			}
			r.offset += int64(chunk)
			p = p[chunk:]
			n += chunk
		default:
			suffixOff := r.offset - padEnd
			copied := copy(p, r.suffix[suffixOff:])
			r.offset += int64(copied)
			p = p[copied:]
			n += copied
		}
	}
	if r.offset >= total {
		return n, io.EOF
	}
	return n, nil
}
