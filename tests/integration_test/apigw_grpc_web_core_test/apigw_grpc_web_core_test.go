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

// Package apigw_grpc_web_core_test verifies core API Gateway unary gRPC-Web
// routing and per-route backend token injection.
package apigw_grpc_web_core_test

import (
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

// TestMain runs the test suite and tears down shared test environments.
func TestMain(m *testing.M) {
	code := m.Run()
	env.TearDownAll(nil, sharedEnv)
	os.Exit(code)
}

// TestGRPCWebUnary verifies unary gRPC-Web calls and OK trailer status.
func TestGRPCWebUnary(t *testing.T) {
	s := setupGRPCWebCoreEnv(t)
	addr := s.ListenerAddr()
	resp, trailer, err := client.MakeGRPCWebCall(addr, "ListShelves", "", nil)
	if err != nil {
		t.Fatalf("client.MakeGRPCWebCall(%q, %q) failed: %v", addr, "ListShelves", err)
	}
	want := `{"shelves":[{"id":"100","theme":"Kids"},{"id":"200","theme":"Classic"}]}`
	if err := util.JsonEqual(want, resp); err != nil {
		t.Errorf("client.MakeGRPCWebCall(%q, %q) response mismatch: %v", addr, "ListShelves", err)
	}
	if got, wantStatus := trailer["grpc-status"], "0"; got != wantStatus {
		t.Errorf("client.MakeGRPCWebCall(%q, %q) grpc-status = %q, want %q", addr, "ListShelves", got, wantStatus)
	}
}

// TestGRPCWebTokenInjectionUnary verifies per-method backend audience token
// injection on unary gRPC-Web methods with distinct JwtAudience values.
func TestGRPCWebTokenInjectionUnary(t *testing.T) {
	s := setupGRPCWebCoreEnv(t)
	addr := s.ListenerAddr()

	tests := []struct {
		name      string
		method    string
		wantToken string
		wantJSON  string
	}{
		{
			name:      "list_shelves",
			method:    "ListShelves",
			wantToken: "fake-token-grpcweb-list-shelves",
			wantJSON:  `{"shelves":[{"id":"100","theme":"Kids"},{"id":"200","theme":"Classic"}]}`,
		},
		{
			name:      "delete_shelf",
			method:    "DeleteShelf",
			wantToken: "fake-token-grpcweb-delete-shelf",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, trailer, err := client.MakeGRPCWebCall(addr, tc.method, "", http.Header{
				"x-require-backend-auth":        []string{"true"},
				"x-expected-backend-auth-token": []string{tc.wantToken},
			})
			if err != nil {
				t.Fatalf("client.MakeGRPCWebCall(%q, %q) with backend auth failed: %v", addr, tc.method, err)
			}
			if got, want := trailer["grpc-status"], "0"; got != want {
				t.Errorf("client.MakeGRPCWebCall(%q, %q) grpc-status = %q, want %q", addr, tc.method, got, want)
			}
			if tc.wantJSON != "" {
				if err := util.JsonEqual(tc.wantJSON, resp); err != nil {
					t.Errorf("client.MakeGRPCWebCall(%q, %q) response mismatch: %v", addr, tc.method, err)
				}
			}
		})
	}
}

func setupGRPCWebCoreEnv(t *testing.T) *env.TestEnv {
	t.Helper()
	if sharedEnv != nil {
		return sharedEnv
	}

	s := env.NewTestEnv(platform.TestAPIGWGRPCWebCore, platform.GrpcBookstoreSidecar)
	s.ServiceControlServer.SetDiscardRequests(true)
	s.OverrideAuthentication(&confpb.Authentication{})

	const svc = "endpoints.examples.bookstore.Bookstore"
	methods := []struct {
		name     string
		audience string
		token    string
	}{
		{
			name:     "ListShelves",
			audience: "https://bookstore.example.com/list-shelves",
			token:    "fake-token-grpcweb-list-shelves",
		},
		{
			name:     "DeleteShelf",
			audience: "https://bookstore.example.com/delete-shelf",
			token:    "fake-token-grpcweb-delete-shelf",
		},
	}
	mockMetadata := make(map[string]string, len(methods))
	var usageRules []*confpb.UsageRule
	var backendRules []*confpb.BackendRule
	for _, m := range methods {
		mockMetadata[fmt.Sprintf("%s?format=standard&audience=%s", util.IdentityTokenPath, m.audience)] = m.token
		usageRules = append(usageRules, &confpb.UsageRule{
			Selector:               svc + "." + m.name,
			AllowUnregisteredCalls: true,
		})
		backendRules = append(backendRules, &confpb.BackendRule{
			Selector:       svc + "." + m.name,
			Authentication: &confpb.BackendRule_JwtAudience{JwtAudience: m.audience},
		})
	}
	s.OverrideMockMetadata(mockMetadata, 0)
	s.OverrideUsage(&confpb.Usage{Rules: usageRules})
	s.AppendBackendRules(backendRules)

	args := utils.CommonArgs()
	if err := s.Setup(args); err != nil {
		s.TearDown(t)
		t.Fatalf("s.Setup(%v) failed: %v", args, err)
	}
	sharedEnv = s
	return sharedEnv
}
