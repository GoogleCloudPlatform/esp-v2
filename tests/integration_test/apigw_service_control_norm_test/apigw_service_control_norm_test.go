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

// Package apigw_service_control_norm_test tests ESPv2 API Gateway path
// normalization and mutation edge cases with API key Service Control checks
// and reporting.
package apigw_service_control_norm_test

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GoogleCloudPlatform/esp-v2/tests/endpoints/echo/client"
	"github.com/GoogleCloudPlatform/esp-v2/tests/env"
	"github.com/GoogleCloudPlatform/esp-v2/tests/env/platform"
	"github.com/GoogleCloudPlatform/esp-v2/tests/utils"

	confpb "google.golang.org/genproto/googleapis/api/serviceconfig"
)

const (
	echoOperation        = "1.echo_api_endpoints_cloudesf_testing_cloud_goog.Echo"
	unknownOperationName = "<Unknown Operation Name>"
)

var (
	sharedNormEnv *env.TestEnv
	apiKeySeq     atomic.Int64
)

// TestMain runs the package tests and tears down the shared test environment.
func TestMain(m *testing.M) {
	code := m.Run()
	tearDownSharedEnvs(nil)
	os.Exit(code)
}

// TestExactAPIKeyEscapedSlashes verifies that requests with escaped slashes
// (%2f) on an API-key-protected exact POST route (/echo) return HTTP 404 Not
// Found and emit a Service Control report, while canonical requests pass Check
// and Report.
func TestExactAPIKeyEscapedSlashes(t *testing.T) {
	s := setupExactAPIKeyNormEnv(t)

	t.Run("authorized_exact", func(t *testing.T) {
		apiKey := nextAPIKey("api-key-72")
		reqURL := s.ListenerURL("/echo?key=" + apiKey)
		resp, err := client.DoWithHeaders(reqURL, http.MethodPost, "test message", nil)
		if err != nil {
			t.Fatalf("client.DoWithHeaders(%q, POST) failed: %v", reqURL, err)
		}
		if !strings.Contains(string(resp), "test message") {
			t.Errorf("client.DoWithHeaders(%q, POST) = %q, want substring %q", reqURL, string(resp), "test message")
		}

		scRequests, err := s.ServiceControlServer.GetRequests(2)
		if err != nil {
			t.Fatalf("s.ServiceControlServer.GetRequests(2) failed: %v", err)
		}
		wantSC := utils.ServiceControlExpectation{
			OperationName: echoOperation,
			ConsumerID:    "api_key:" + apiKey,
			HTTPMethod:    http.MethodPost,
			HTTPStatus:    http.StatusOK,
		}
		if err := utils.VerifyCheckAndReportRequests(scRequests, wantSC); err != nil {
			t.Errorf("utils.VerifyCheckAndReportRequests(POST %q) failed: %v", reqURL, err)
		}
	})

	t.Run("escaped_slash_rejected", func(t *testing.T) {
		rawPath := "/%2fecho?key=" + nextAPIKey("api-key-72-escaped")
		_, gotStatus, gotBody, err := utils.DoRawPathHTTP(t.Context(), s.ListenerAddr(), http.MethodPost, rawPath, `{"message":"test body"}`, nil)
		if err != nil {
			t.Fatalf("utils.DoRawPathHTTP(POST, %q) failed: %v", rawPath, err)
		}
		if gotStatus != http.StatusNotFound {
			t.Errorf("utils.DoRawPathHTTP(POST, %q) status = %d, want %d (body: %q)", rawPath, gotStatus, http.StatusNotFound, gotBody)
		}

		scRequests, err := s.ServiceControlServer.GetRequests(1)
		if err != nil {
			t.Fatalf("s.ServiceControlServer.GetRequests(1) failed: %v", err)
		}
		wantSC := utils.ServiceControlExpectation{
			OperationName:         unknownOperationName,
			ExpectEmptyConsumerID: true,
			HTTPMethod:            http.MethodPost,
			HTTPStatus:            http.StatusNotFound,
		}
		if err := utils.VerifyReportRequest(scRequests[0], wantSC); err != nil {
			t.Errorf("utils.VerifyReportRequest(POST %q) failed: %v", rawPath, err)
		}
	})
}

// TestExactAPIKeyNullBytesAndCRLF verifies null-byte (%00) and CRLF (%0d%0a)
// rejection and Service Control error reporting on an API-key-protected exact
// POST route (/echo).
func TestExactAPIKeyNullBytesAndCRLF(t *testing.T) {
	s := setupExactAPIKeyNormEnv(t)

	testCases := []struct {
		name       string
		pathPrefix string
		body       string
		wantStatus int
	}{
		{
			name:       "null_byte",
			pathPrefix: "/echo%00payload?key=",
			body:       `{"message":"null byte body"}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			// Exact routes such as /echo compile to Envoy
			// RouteMatch_Path exact matchers (whereas wildcard
			// routes use RouteMatch_SafeRegex), followed by the
			// catch-all deny_all route. Because /echo%0d%0a... does
			// not match RouteMatch_Path("/echo"), Envoy routes it
			// to deny_all and returns 404 Not Found.
			name:       "crlf",
			pathPrefix: "/echo%0d%0aInjected-Header:%20bad?key=",
			body:       `{"message":"crlf body"}`,
			wantStatus: http.StatusNotFound,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			rawPath := tc.pathPrefix + nextAPIKey("api-key-73-"+tc.name)
			_, gotStatus, gotBody, err := utils.DoRawPathHTTP(t.Context(), s.ListenerAddr(), http.MethodPost, rawPath, tc.body, nil)
			if err != nil {
				t.Fatalf("utils.DoRawPathHTTP(POST, %q) failed: %v", rawPath, err)
			}
			if gotStatus != tc.wantStatus {
				t.Errorf("utils.DoRawPathHTTP(POST, %q) status = %d, want %d (body: %q)", rawPath, gotStatus, tc.wantStatus, gotBody)
			}

			scRequests, err := s.ServiceControlServer.GetRequests(1)
			if err != nil {
				t.Fatalf("s.ServiceControlServer.GetRequests(1) failed: %v", err)
			}
			wantSC := utils.ServiceControlExpectation{
				OperationName:         unknownOperationName,
				ExpectEmptyConsumerID: true,
				HTTPMethod:            http.MethodPost,
				HTTPStatus:            tc.wantStatus,
			}
			if err := utils.VerifyReportRequest(scRequests[0], wantSC); err != nil {
				t.Errorf("utils.VerifyReportRequest(POST %q) failed: %v", rawPath, err)
			}
		})
	}
}

// TestExactAPIKeyPathTraversal verifies that raw (/../) and percent-encoded
// (%2E%2E) dot-segment traversals resolving to an API-key-protected exact POST
// route (/echo) enforce API-key authentication (401 without key, 200 with key).
func TestExactAPIKeyPathTraversal(t *testing.T) {
	s := setupExactAPIKeyNormEnv(t)

	testCases := []struct {
		name       string
		pathPrefix string
		keyPrefix  string
		body       string
		wantInBody string
	}{
		{
			name:       "raw_traversal",
			pathPrefix: "/other/../echo?key=",
			keyPrefix:  "api-key-74-raw",
			body:       `{"message":"traversal message"}`,
			wantInBody: "traversal message",
		},
		{
			name:       "percent_encoded_traversal",
			pathPrefix: "/foo/bar/%2E%2E/%2E%2E/echo?key=",
			keyPrefix:  "api-key-74-percent",
			body:       `{"message":"percent traversal message"}`,
			wantInBody: "percent traversal message",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			apiKey := nextAPIKey(tc.keyPrefix)
			rawPath := tc.pathPrefix + apiKey
			_, gotStatus, gotBody, err := utils.DoRawPathHTTP(t.Context(), s.ListenerAddr(), http.MethodPost, rawPath, tc.body, nil)
			if err != nil {
				t.Fatalf("utils.DoRawPathHTTP(POST, %q) failed: %v", rawPath, err)
			}
			if gotStatus != http.StatusOK {
				t.Fatalf("utils.DoRawPathHTTP(POST, %q) status = %d, want %d (body: %q)", rawPath, gotStatus, http.StatusOK, gotBody)
			}
			if !strings.Contains(gotBody, tc.wantInBody) {
				t.Errorf("utils.DoRawPathHTTP(POST, %q) body = %q, want substring %q", rawPath, gotBody, tc.wantInBody)
			}

			scRequests, err := s.ServiceControlServer.GetRequests(2)
			if err != nil {
				t.Fatalf("s.ServiceControlServer.GetRequests(2) failed: %v", err)
			}
			wantSC := utils.ServiceControlExpectation{
				OperationName: echoOperation,
				ConsumerID:    "api_key:" + apiKey,
				HTTPMethod:    http.MethodPost,
				HTTPStatus:    http.StatusOK,
			}
			if err := utils.VerifyCheckAndReportRequests(scRequests, wantSC); err != nil {
				t.Errorf("utils.VerifyCheckAndReportRequests(POST %q) failed: %v", rawPath, err)
			}
		})
	}

	unauthCases := []struct {
		name    string
		rawPath string
	}{
		{name: "raw_traversal_missing_api_key", rawPath: "/other/../echo"},
		{name: "percent_encoded_traversal_missing_api_key", rawPath: "/foo/bar/%2E%2E/%2E%2E/echo"},
	}
	for _, tc := range unauthCases {
		t.Run(tc.name, func(t *testing.T) {
			_, gotStatus, gotBody, err := utils.DoRawPathHTTP(t.Context(), s.ListenerAddr(), http.MethodPost, tc.rawPath, `{"message":"unauth"}`, nil)
			if err != nil {
				t.Fatalf("utils.DoRawPathHTTP(POST, %q) failed: %v", tc.rawPath, err)
			}
			if gotStatus != http.StatusUnauthorized {
				t.Errorf("utils.DoRawPathHTTP(POST, %q) status = %d, want %d (body: %q)", tc.rawPath, gotStatus, http.StatusUnauthorized, gotBody)
			}

			scRequests, err := s.ServiceControlServer.GetRequests(1)
			if err != nil {
				t.Fatalf("s.ServiceControlServer.GetRequests(1) for POST %q failed: %v", tc.rawPath, err)
			}
			wantSC := utils.ServiceControlExpectation{
				OperationName:         echoOperation,
				ExpectEmptyConsumerID: true,
				HTTPMethod:            http.MethodPost,
				HTTPStatus:            http.StatusUnauthorized,
			}
			if err := utils.VerifyReportRequest(scRequests[0], wantSC); err != nil {
				t.Errorf("utils.VerifyReportRequest(POST %q) failed: %v", tc.rawPath, err)
			}
		})
	}
}

// TestExactAPIKeyMatrixParams verifies that matrix parameters (;param=val) on
// an API-key-protected exact POST route (/echo) fail route matching with HTTP
// 404 Not Found and report the status to Service Control.
func TestExactAPIKeyMatrixParams(t *testing.T) {
	s := setupExactAPIKeyNormEnv(t)

	t.Run("canonical", func(t *testing.T) {
		apiKey := nextAPIKey("api-key-75")
		reqURL := s.ListenerURL("/echo?key=" + apiKey)
		resp, err := client.DoWithHeaders(reqURL, http.MethodPost, "matrix canonical message", nil)
		if err != nil {
			t.Fatalf("client.DoWithHeaders(%q, POST) failed: %v", reqURL, err)
		}
		if !strings.Contains(string(resp), "matrix canonical message") {
			t.Errorf("client.DoWithHeaders(%q, POST) = %q, want substring %q", reqURL, string(resp), "matrix canonical message")
		}

		scRequests, err := s.ServiceControlServer.GetRequests(2)
		if err != nil {
			t.Fatalf("s.ServiceControlServer.GetRequests(2) failed: %v", err)
		}
		wantSC := utils.ServiceControlExpectation{
			OperationName: echoOperation,
			ConsumerID:    "api_key:" + apiKey,
			HTTPMethod:    http.MethodPost,
			HTTPStatus:    http.StatusOK,
		}
		if err := utils.VerifyCheckAndReportRequests(scRequests, wantSC); err != nil {
			t.Errorf("utils.VerifyCheckAndReportRequests(POST %q) failed: %v", reqURL, err)
		}
	})

	t.Run("matrix_param", func(t *testing.T) {
		rawPath := "/echo;param=val?key=" + nextAPIKey("api-key-75-matrix")
		_, gotStatus, gotBody, err := utils.DoRawPathHTTP(t.Context(), s.ListenerAddr(), http.MethodPost, rawPath, `{"message":"matrix body"}`, nil)
		if err != nil {
			t.Fatalf("utils.DoRawPathHTTP(POST, %q) failed: %v", rawPath, err)
		}
		if gotStatus != http.StatusNotFound {
			t.Errorf("utils.DoRawPathHTTP(POST, %q) status = %d, want %d (body: %q)", rawPath, gotStatus, http.StatusNotFound, gotBody)
		}

		scRequests, err := s.ServiceControlServer.GetRequests(1)
		if err != nil {
			t.Fatalf("s.ServiceControlServer.GetRequests(1) failed: %v", err)
		}
		wantSC := utils.ServiceControlExpectation{
			OperationName:         unknownOperationName,
			ExpectEmptyConsumerID: true,
			HTTPMethod:            http.MethodPost,
			HTTPStatus:            http.StatusNotFound,
		}
		if err := utils.VerifyReportRequest(scRequests[0], wantSC); err != nil {
			t.Errorf("utils.VerifyReportRequest(POST %q) failed: %v", rawPath, err)
		}
	})
}

// TestExactAPIKeyDoubleAndTrailingSlashes verifies that redundant leading and
// trailing slashes on an API-key-protected exact POST route (/echo) are
// normalized and pass Service Control Check and Report.
func TestExactAPIKeyDoubleAndTrailingSlashes(t *testing.T) {
	s := setupExactAPIKeyNormEnv(t)

	testCases := []struct {
		name       string
		pathPrefix string
		keyPrefix  string
		body       string
	}{
		{
			name:       "double_slash",
			pathPrefix: "//echo?key=",
			keyPrefix:  "api-key-76-double",
			body:       "double slash message",
		},
		{
			name:       "triple_slash",
			pathPrefix: "///echo?key=",
			keyPrefix:  "api-key-76-triple",
			body:       "triple slash message",
		},
		{
			name:       "trailing_slash",
			pathPrefix: "/echo/?key=",
			keyPrefix:  "api-key-76-trailing",
			body:       "trailing slash message",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			apiKey := nextAPIKey(tc.keyPrefix)
			reqURL := s.ListenerURL(tc.pathPrefix + apiKey)
			resp, err := client.DoWithHeaders(reqURL, http.MethodPost, tc.body, nil)
			if err != nil {
				t.Fatalf("client.DoWithHeaders(%q, POST) failed: %v", reqURL, err)
			}
			if !strings.Contains(string(resp), tc.body) {
				t.Errorf("client.DoWithHeaders(%q, POST) = %q, want substring %q", reqURL, string(resp), tc.body)
			}

			scRequests, err := s.ServiceControlServer.GetRequests(2)
			if err != nil {
				t.Fatalf("s.ServiceControlServer.GetRequests(2) failed: %v", err)
			}
			wantSC := utils.ServiceControlExpectation{
				OperationName: echoOperation,
				ConsumerID:    "api_key:" + apiKey,
				HTTPMethod:    http.MethodPost,
				HTTPStatus:    http.StatusOK,
			}
			if err := utils.VerifyCheckAndReportRequests(scRequests, wantSC); err != nil {
				t.Errorf("utils.VerifyCheckAndReportRequests(POST %q) failed: %v", reqURL, err)
			}
		})
	}

	unauthCases := []struct {
		name    string
		rawPath string
	}{
		{name: "double_slash_missing_api_key", rawPath: "//echo"},
		{name: "trailing_slash_missing_api_key", rawPath: "/echo/"},
	}
	for _, tc := range unauthCases {
		t.Run(tc.name, func(t *testing.T) {
			_, gotStatus, gotBody, err := utils.DoRawPathHTTP(t.Context(), s.ListenerAddr(), http.MethodPost, tc.rawPath, `{"message":"unauth"}`, nil)
			if err != nil {
				t.Fatalf("utils.DoRawPathHTTP(POST, %q) failed: %v", tc.rawPath, err)
			}
			if gotStatus != http.StatusUnauthorized {
				t.Errorf("utils.DoRawPathHTTP(POST, %q) status = %d, want %d (body: %q)", tc.rawPath, gotStatus, http.StatusUnauthorized, gotBody)
			}

			scRequests, err := s.ServiceControlServer.GetRequests(1)
			if err != nil {
				t.Fatalf("s.ServiceControlServer.GetRequests(1) for POST %q failed: %v", tc.rawPath, err)
			}
			wantSC := utils.ServiceControlExpectation{
				OperationName:         echoOperation,
				ExpectEmptyConsumerID: true,
				HTTPMethod:            http.MethodPost,
				HTTPStatus:            http.StatusUnauthorized,
			}
			if err := utils.VerifyReportRequest(scRequests[0], wantSC); err != nil {
				t.Errorf("utils.VerifyReportRequest(POST %q) failed: %v", tc.rawPath, err)
			}
		})
	}
}

// TestExactAPIKeyMalformedEncoding verifies that malformed percent-encodings
// (%ZZ and %2) on an API-key-protected exact POST route (/echo) return HTTP
// 404 Not Found and emit a Service Control report.
func TestExactAPIKeyMalformedEncoding(t *testing.T) {
	s := setupExactAPIKeyNormEnv(t)

	testCases := []struct {
		name       string
		pathPrefix string
	}{
		{
			name:       "invalid_hex",
			pathPrefix: "/echo%ZZ?key=",
		},
		{
			name:       "incomplete_percent",
			pathPrefix: "/echo%2?key=",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			rawPath := tc.pathPrefix + nextAPIKey("api-key-77-"+tc.name)
			rawReq := fmt.Sprintf("POST %s HTTP/1.1\r\nHost: 127.0.0.1\r\nContent-Length: 0\r\nConnection: close\r\n\r\n", rawPath)
			statusLine, err := utils.SendRawTCPStatusLine(t.Context(), s.ListenerAddr(), rawReq, 5*time.Second)
			if err != nil {
				t.Fatalf("utils.SendRawTCPStatusLine(%q) failed: %v", tc.name, err)
			}
			// Exact routes such as /echo compile to Envoy
			// RouteMatch_Path exact matchers (whereas wildcard
			// routes use RouteMatch_SafeRegex), so /echo%ZZ and
			// /echo%2 do not match /echo and fall through to the
			// catch-all deny_all route (404 Not Found), emitting a
			// Service Control ReportRequest for
			// <Unknown Operation Name>.
			if !strings.HasPrefix(statusLine, "HTTP/1.1 404") {
				t.Errorf("utils.SendRawTCPStatusLine(%q) = %q, want prefix %q", tc.name, statusLine, "HTTP/1.1 404")
			}

			scRequests, err := s.ServiceControlServer.GetRequests(1)
			if err != nil {
				t.Fatalf("s.ServiceControlServer.GetRequests(1) failed: %v", err)
			}
			wantSC := utils.ServiceControlExpectation{
				OperationName:         unknownOperationName,
				ExpectEmptyConsumerID: true,
				HTTPMethod:            http.MethodPost,
				HTTPStatus:            http.StatusNotFound,
			}
			if err := utils.VerifyReportRequest(scRequests[0], wantSC); err != nil {
				t.Errorf("utils.VerifyReportRequest(POST %q) failed: %v", tc.name, err)
			}
		})
	}
}

func nextAPIKey(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, apiKeySeq.Add(1))
}

func tearDownSharedEnvs(t *testing.T) {
	if t != nil {
		t.Helper()
	}
	envs := []*env.TestEnv{sharedNormEnv}
	sharedNormEnv = nil
	env.TearDownAll(t, envs...)
}

func setupExactAPIKeyNormEnv(t *testing.T) *env.TestEnv {
	t.Helper()
	if sharedNormEnv != nil {
		return sharedNormEnv
	}

	s := env.NewTestEnv(platform.TestAPIGWServiceControlNorm, platform.EchoSidecar)
	s.OverrideUsage(&confpb.Usage{
		Rules: []*confpb.UsageRule{
			{Selector: echoOperation},
		},
	})
	if err := s.Setup(utils.CommonArgs()); err != nil {
		env.TearDownAll(t, s)
		t.Fatalf("s.Setup() failed: %v", err)
	}
	sharedNormEnv = s
	return sharedNormEnv
}
