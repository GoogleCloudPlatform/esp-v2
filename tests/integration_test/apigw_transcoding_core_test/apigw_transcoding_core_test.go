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

// Package apigw_transcoding_core_test verifies API Gateway core gRPC
// transcoding, gRPC-Web coexistence, and per-route backend token injection
// across exact, prefix/wildcard, and custom-verb routes.
package apigw_transcoding_core_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"testing"

	"github.com/GoogleCloudPlatform/esp-v2/src/go/util"
	"github.com/GoogleCloudPlatform/esp-v2/tests/endpoints/bookstore_grpc/client"
	"github.com/GoogleCloudPlatform/esp-v2/tests/env"
	"github.com/GoogleCloudPlatform/esp-v2/tests/env/platform"
	"github.com/GoogleCloudPlatform/esp-v2/tests/utils"

	confpb "google.golang.org/genproto/googleapis/api/serviceconfig"
)

var sharedEnv *env.TestEnv

// TestMain runs the test suite and tears down the shared test environment.
func TestMain(m *testing.M) {
	code := m.Run()
	env.TearDownAll(nil, sharedEnv)
	os.Exit(code)
}

// TestGRPCWebCoexistence verifies gRPC-Web calls (which route directly by
// /<service>/<method> rather than HttpRule path templates) coexist with HTTP
// transcoding rules on the same Bookstore service.
func TestGRPCWebCoexistence(t *testing.T) {
	s := setupTranscodingCoreEnv(t)
	addr := s.ListenerAddr()

	tests := []struct {
		name     string
		method   string
		wantJSON string
	}{
		{
			name:     "list_shelves",
			method:   "ListShelves",
			wantJSON: `{"shelves":[{"id":"100","theme":"Kids"},{"id":"200","theme":"Classic"}]}`,
		},
		{
			name:     "get_shelf",
			method:   "GetShelf",
			wantJSON: `{"id":"100","theme":"Kids"}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, trailer, err := client.MakeGRPCWebCall(addr, tc.method, "", nil)
			if err != nil {
				t.Fatalf("client.MakeGRPCWebCall(%q) failed: %v", tc.method, err)
			}
			if err := util.JsonEqual(tc.wantJSON, resp); err != nil {
				t.Errorf("client.MakeGRPCWebCall(%q) JSON mismatch (got %q, want %q):\n%v", tc.method, resp, tc.wantJSON, err)
			}
			if got := trailer["grpc-status"]; got != "0" {
				t.Errorf("client.MakeGRPCWebCall(%q) grpc-status = %q, want %q", tc.method, got, "0")
			}
		})
	}
}

// TestExactOpenGRPCTranscoding verifies gRPC transcoding on an exact route.
func TestExactOpenGRPCTranscoding(t *testing.T) {
	s := setupTranscodingCoreEnv(t)
	resp, err := client.MakeCall("http", s.ListenerAddr(), http.MethodGet, "/v1/shelves", "", nil)
	if err != nil {
		t.Fatalf("client.MakeCall(GET /v1/shelves) failed: %v", err)
	}
	want := `{"shelves":[{"id":"100","theme":"Kids"},{"id":"200","theme":"Classic"}]}`
	if err := util.JsonEqual(want, resp); err != nil {
		t.Errorf("GET /v1/shelves JSON mismatch (got %q, want %q):\n%v", resp, want, err)
	}
}

// TestExactOpenTokenInjection verifies per-route backend token injection on an
// exact transcoding route.
func TestExactOpenTokenInjection(t *testing.T) {
	s := setupTranscodingCoreEnv(t)
	resp, err := client.MakeCall("http", s.ListenerAddr(), http.MethodGet, "/v1/shelves", "", http.Header{
		"x-require-backend-auth":        []string{"true"},
		"x-expected-backend-auth-token": []string{"fake-token-transcoding-list-shelves"},
	})
	if err != nil {
		t.Fatalf("client.MakeCall(GET /v1/shelves with backend auth) failed: %v", err)
	}
	want := `{"shelves":[{"id":"100","theme":"Kids"},{"id":"200","theme":"Classic"}]}`
	if err := util.JsonEqual(want, resp); err != nil {
		t.Errorf("GET /v1/shelves JSON mismatch (got %q, want %q):\n%v", resp, want, err)
	}
}

// TestExactMultiMethodHTTPREST verifies multiple explicit HTTP methods on an
// exact route and 405 rejection for disallowed methods.
func TestExactMultiMethodHTTPREST(t *testing.T) {
	s := setupTranscodingCoreEnv(t)
	baseURL := s.ListenerURL("/v1/shelves")

	_, statusGet, bodyGet, err := utils.DoHTTP(t.Context(), baseURL, http.MethodGet, "", nil)
	if err != nil || statusGet != http.StatusOK {
		t.Errorf("GET /v1/shelves status = %d, err = %v, want %d (body: %q)", statusGet, err, http.StatusOK, bodyGet)
	}

	_, statusPost, bodyPost, err := utils.DoHTTP(t.Context(), baseURL, http.MethodPost, `{"id":301,"theme":"History"}`, map[string]string{
		"Content-Type": "application/json",
	})
	if err != nil || statusPost != http.StatusOK {
		t.Errorf("POST /v1/shelves status = %d, err = %v, want %d (body: %q)", statusPost, err, http.StatusOK, bodyPost)
	} else {
		t.Cleanup(func() {
			delURL := s.ListenerURL("/v1/shelves/301")
			_, status, body, err := utils.DoHTTP(context.Background(), delURL, http.MethodDelete, "", nil)
			if err != nil || status != http.StatusOK {
				t.Errorf("cleanup DELETE /v1/shelves/301 status = %d, err = %v, want %d (body: %q)", status, err, http.StatusOK, body)
			}
		})
	}

	_, statusPut, bodyPut, err := utils.DoHTTP(t.Context(), baseURL, http.MethodPut, `{}`, nil)
	if err != nil || statusPut != http.StatusMethodNotAllowed {
		t.Errorf("PUT /v1/shelves status = %d, err = %v, want %d (body: %q)", statusPut, err, http.StatusMethodNotAllowed, bodyPut)
	}
}

// TestPrefixWildcardOpenHTTPREST verifies HTTP REST transcoding on a
// prefix/wildcard route.
func TestPrefixWildcardOpenHTTPREST(t *testing.T) {
	s := setupTranscodingCoreEnv(t)
	resp, err := client.MakeCall("http", s.ListenerAddr(), http.MethodGet, "/v1/shelves/100", "", nil)
	if err != nil {
		t.Fatalf("client.MakeCall(GET /v1/shelves/100) failed: %v", err)
	}
	want := `{"id":"100","theme":"Kids"}`
	if err := util.JsonEqual(want, resp); err != nil {
		t.Errorf("GET /v1/shelves/100 JSON mismatch (got %q, want %q):\n%v", resp, want, err)
	}
}

// TestPrefixWildcardOpenGRPCTranscoding verifies gRPC transcoding on a
// prefix/wildcard route.
func TestPrefixWildcardOpenGRPCTranscoding(t *testing.T) {
	s := setupTranscodingCoreEnv(t)
	resp, err := client.MakeCall("http", s.ListenerAddr(), http.MethodGet, "/v1/shelves/200", "", nil)
	if err != nil {
		t.Fatalf("client.MakeCall(GET /v1/shelves/200) failed: %v", err)
	}
	want := `{"id":"200","theme":"Classic"}`
	if err := util.JsonEqual(want, resp); err != nil {
		t.Errorf("GET /v1/shelves/200 JSON mismatch (got %q, want %q):\n%v", resp, want, err)
	}
}

// TestPrefixWildcardOpenTokenInjection verifies per-route backend token
// injection on a prefix/wildcard transcoding route.
func TestPrefixWildcardOpenTokenInjection(t *testing.T) {
	s := setupTranscodingCoreEnv(t)
	resp, err := client.MakeCall("http", s.ListenerAddr(), http.MethodGet, "/v1/shelves/100", "", http.Header{
		"x-require-backend-auth":        []string{"true"},
		"x-expected-backend-auth-token": []string{"fake-token-transcoding-get-shelf"},
	})
	if err != nil {
		t.Fatalf("client.MakeCall(GET /v1/shelves/100 with backend auth) failed: %v", err)
	}
	want := `{"id":"100","theme":"Kids"}`
	if err := util.JsonEqual(want, resp); err != nil {
		t.Errorf("GET /v1/shelves/100 JSON mismatch (got %q, want %q):\n%v", resp, want, err)
	}
}

// TestPrefixWildcardMultiMethodHTTPREST verifies multiple explicit HTTP
// methods on a prefix/wildcard route without mutating shared fixture shelves.
func TestPrefixWildcardMultiMethodHTTPREST(t *testing.T) {
	s := setupTranscodingCoreEnv(t)

	// Read fixture shelf 100 (BookstoreServerV1Impl.CreateShelf does not
	// persist new shelves for GetShelf), then create and delete a
	// temporary shelf 302 so fixture shelf 100 is never deleted on
	// sharedEnv.
	_, statusGet, bodyGet, err := utils.DoHTTP(t.Context(), s.ListenerURL("/v1/shelves/100"), http.MethodGet, "", nil)
	if err != nil || statusGet != http.StatusOK {
		t.Errorf("GET /v1/shelves/100 status = %d, err = %v, want %d (body: %q)", statusGet, err, http.StatusOK, bodyGet)
	}

	_, statusCreate, bodyCreate, err := utils.DoHTTP(t.Context(), s.ListenerURL("/v1/shelves"), http.MethodPost, `{"id":302,"theme":"Temp"}`, map[string]string{
		"Content-Type": "application/json",
	})
	if err != nil || statusCreate != http.StatusOK {
		t.Fatalf("POST /v1/shelves (temp shelf 302) status = %d, err = %v, want %d (body: %q)", statusCreate, err, http.StatusOK, bodyCreate)
	}

	tempShelfURL := s.ListenerURL("/v1/shelves/302")
	_, statusDel, bodyDel, err := utils.DoHTTP(t.Context(), tempShelfURL, http.MethodDelete, "", nil)
	if err != nil || statusDel != http.StatusOK {
		t.Errorf("DELETE /v1/shelves/302 status = %d, err = %v, want %d (body: %q)", statusDel, err, http.StatusOK, bodyDel)
	}

	_, statusPut, bodyPut, err := utils.DoHTTP(t.Context(), tempShelfURL, http.MethodPut, `{}`, nil)
	if err != nil || statusPut != http.StatusMethodNotAllowed {
		t.Errorf("PUT /v1/shelves/302 status = %d, err = %v, want %d (body: %q)", statusPut, err, http.StatusMethodNotAllowed, bodyPut)
	}
}

// TestPathVarCustomVerbGRPCTranscoding verifies gRPC transcoding on a path
// variable route with a registered custom verb.
func TestPathVarCustomVerbGRPCTranscoding(t *testing.T) {
	s := setupTranscodingCoreEnv(t)
	targetURL := s.ListenerURL("/v1/shelves/200:registeredCustomVerb")
	_, status, body, err := utils.DoHTTP(t.Context(), targetURL, http.MethodPost, `{"id":20060,"title":"CustomVerbBook"}`, map[string]string{
		"Content-Type": "application/json",
	})
	if err != nil || status != http.StatusOK {
		t.Fatalf("POST /v1/shelves/200:registeredCustomVerb status = %d, err = %v, want %d (body: %q)", status, err, http.StatusOK, body)
	}
	want := `{"id":"20060","title":"CustomVerbBook"}`
	if err := util.JsonEqual(want, body); err != nil {
		t.Errorf("POST /v1/shelves/200:registeredCustomVerb JSON mismatch (got %q, want %q):\n%v", body, want, err)
	}
}

// TestPathVarCustomVerbTokenInjection verifies per-route backend token
// injection on a path variable route with a registered custom verb.
func TestPathVarCustomVerbTokenInjection(t *testing.T) {
	s := setupTranscodingCoreEnv(t)
	targetURL := s.ListenerURL("/v1/shelves/200:registeredCustomVerb")
	_, status, body, err := utils.DoHTTP(t.Context(), targetURL, http.MethodPost, `{"id":20061,"title":"CustomVerbAuthBook"}`, map[string]string{
		"Content-Type":                  "application/json",
		"x-require-backend-auth":        "true",
		"x-expected-backend-auth-token": "fake-token-transcoding-custom-verb",
	})
	if err != nil || status != http.StatusOK {
		t.Fatalf("POST /v1/shelves/200:registeredCustomVerb with backend auth status = %d, err = %v, want %d (body: %q)", status, err, http.StatusOK, body)
	}
	want := `{"id":"20061","title":"CustomVerbAuthBook"}`
	if err := util.JsonEqual(want, body); err != nil {
		t.Errorf("POST /v1/shelves/200:registeredCustomVerb JSON mismatch (got %q, want %q):\n%v", body, want, err)
	}
}

func setupTranscodingCoreEnv(t *testing.T) *env.TestEnv {
	t.Helper()
	if sharedEnv != nil {
		return sharedEnv
	}

	s := env.NewTestEnv(platform.TestAPIGWTranscodingCore, platform.GrpcBookstoreSidecar)
	s.ServiceControlServer.SetDiscardRequests(true)
	s.OverrideAuthentication(&confpb.Authentication{})

	const svc = "endpoints.examples.bookstore.Bookstore"
	methods := []struct {
		name  string
		token string
	}{
		{name: "ListShelves", token: "fake-token-transcoding-list-shelves"},
		{name: "CreateShelf", token: "fake-token-transcoding-create-shelf"},
		{name: "GetShelf", token: "fake-token-transcoding-get-shelf"},
		{name: "DeleteShelf", token: "fake-token-transcoding-delete-shelf"},
		{name: "CreateBookWithCustomVerb", token: "fake-token-transcoding-custom-verb"},
	}
	mockMetadata := make(map[string]string, len(methods))
	var usageRules []*confpb.UsageRule
	var backendRules []*confpb.BackendRule
	for _, m := range methods {
		audience := "https://bookstore.example.com/" + m.name
		mockMetadata[fmt.Sprintf("%s?format=standard&audience=%s", util.IdentityTokenPath, audience)] = m.token
		usageRules = append(usageRules, &confpb.UsageRule{
			Selector:               svc + "." + m.name,
			AllowUnregisteredCalls: true,
		})
		backendRules = append(backendRules, &confpb.BackendRule{
			Selector:       svc + "." + m.name,
			Authentication: &confpb.BackendRule_JwtAudience{JwtAudience: audience},
		})
	}
	s.OverrideMockMetadata(mockMetadata, 0)
	s.OverrideUsage(&confpb.Usage{Rules: usageRules})
	s.AppendBackendRules(backendRules)

	if err := s.Setup(utils.CommonArgs()); err != nil {
		s.TearDown(t)
		t.Fatalf("s.Setup(utils.CommonArgs()) failed: %v", err)
	}
	sharedEnv = s
	return sharedEnv
}
