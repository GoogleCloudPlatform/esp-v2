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

// Package apigw_service_control_shadow_test tests ESPv2 API Gateway shadowed
// wildcard route precedence, authentication enforcement, and Service Control
// reporting.
package apigw_service_control_shadow_test

import (
	"fmt"
	"net/http"
	"os"
	"sync/atomic"
	"testing"

	"github.com/GoogleCloudPlatform/esp-v2/src/go/util"
	"github.com/GoogleCloudPlatform/esp-v2/tests/endpoints/echo/client"
	"github.com/GoogleCloudPlatform/esp-v2/tests/env"
	"github.com/GoogleCloudPlatform/esp-v2/tests/env/components"
	"github.com/GoogleCloudPlatform/esp-v2/tests/env/platform"
	"github.com/GoogleCloudPlatform/esp-v2/tests/env/testdata"
	"github.com/GoogleCloudPlatform/esp-v2/tests/utils"

	annotationspb "google.golang.org/genproto/googleapis/api/annotations"
	confpb "google.golang.org/genproto/googleapis/api/serviceconfig"
	apipb "google.golang.org/genproto/protobuf/api"
)

const echoV2Service = "2.echo_api_endpoints_cloudesf_testing_cloud_goog"

var (
	sharedShadowEnv *env.TestEnv
	apiKeySeq       atomic.Int64
)

// TestMain runs the package tests and tears down the shared test environment.
func TestMain(m *testing.M) {
	code := m.Run()
	env.TearDownAll(nil, sharedShadowEnv)
	sharedShadowEnv = nil
	os.Exit(code)
}

func nextAPIKey(suffix string) string {
	return fmt.Sprintf("api-key-%s-%d", suffix, apiKeySeq.Add(1))
}

// TestExactShadowedWildcardUnauthenticatedExactRouteSucceeds verifies that an
// unauthenticated request to a public exact route succeeds and reports the
// exact operation when a broader wildcard route requires authentication.
func TestExactShadowedWildcardUnauthenticatedExactRouteSucceeds(t *testing.T) {
	s := setupShadowEnv(t)

	reqURL := s.ListenerURL("/echoMethod/exact/public")
	resp, err := client.DoWithHeaders(reqURL, http.MethodGet, "", nil)
	if err != nil {
		t.Fatalf("client.DoWithHeaders(%q, GET) failed: %v", reqURL, err)
	}
	const wantResp = `{"RequestMethod": "GET"}`
	if err := util.JsonEqual(wantResp, string(resp)); err != nil {
		t.Errorf("client.DoWithHeaders(%q, GET) = %q, want JSON %q: %v", reqURL, string(resp), wantResp, err)
	}

	scRequests, err := s.ServiceControlServer.GetRequests(1)
	if err != nil {
		t.Fatalf("s.ServiceControlServer.GetRequests(1) failed: %v", err)
	}
	wantSC := utils.ServiceControlExpectation{
		OperationName:         echoV2Service + ".EchoMethodPublicExact",
		ExpectEmptyConsumerID: true,
		HTTPMethod:            http.MethodGet,
		HTTPStatus:            http.StatusOK,
		AuthHeader:            components.FakeAccessBearerAuthHeader,
	}
	if err := utils.VerifyReportRequest(scRequests[0], wantSC); err != nil {
		t.Errorf("utils.VerifyReportRequest(GET %q) failed: %v", reqURL, err)
	}
}

// TestShadowedWildcardSuccessfulRequests verifies route precedence and Service
// Control Check and Report telemetry for public and authenticated requests
// across exact, single-segment, and multi-segment shadowed wildcard routes.
func TestShadowedWildcardSuccessfulRequests(t *testing.T) {
	s := setupShadowEnv(t)

	testCases := []struct {
		name      string
		path      string
		keySuffix string
		headers   map[string]string
		wantCheck bool
		wantOp    string
	}{
		{
			name:      "exact_shadowed_authenticated_wildcard",
			path:      "/echoMethod/exact/other-secure-item",
			keySuffix: "shadow-exact-wild",
			wantCheck: true,
			wantOp:    echoV2Service + ".EchoMethodWildcardAuth",
		},
		{
			name:   "single_wildcard_unauthenticated_precedence",
			path:   "/echoMethod/single/public/open-item-123",
			wantOp: echoV2Service + ".EchoMethodPublicWildcard",
		},
		{
			name:      "single_wildcard_authenticated_catch_all",
			path:      "/echoMethod/single/secure/sub/nested",
			keySuffix: "shadow-single-catchall",
			wantCheck: true,
			wantOp:    echoV2Service + ".EchoMethodCatchAllAuth",
		},
		{
			name:   "multi_segment_unauthenticated_deep_open_path",
			path:   "/echoMethod/multi/open/deep/sub/path/resource",
			wantOp: echoV2Service + ".EchoMethodOpenMultiWildcard",
		},
		{
			name:      "multi_segment_authenticated_private_path",
			path:      "/echoMethod/multi/private/deep/sub/path/resource",
			keySuffix: "shadow-multi-parent",
			headers: map[string]string{
				"Authorization": "Bearer " + testdata.FakeCloudTokenMultiAudiences,
			},
			wantCheck: true,
			wantOp:    echoV2Service + ".EchoMethodParentWildcardAuth",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			path := tc.path
			wantSC := utils.ServiceControlExpectation{
				OperationName: tc.wantOp,
				HTTPMethod:    http.MethodGet,
				HTTPStatus:    http.StatusOK,
				AuthHeader:    components.FakeAccessBearerAuthHeader,
			}
			if tc.keySuffix != "" {
				apiKey := nextAPIKey(tc.keySuffix)
				path = fmt.Sprintf("%s?key=%s", tc.path, apiKey)
				wantSC.ConsumerID = "api_key:" + apiKey
			} else {
				wantSC.ExpectEmptyConsumerID = true
			}

			reqURL := s.ListenerURL(path)
			resp, err := client.DoWithHeaders(reqURL, http.MethodGet, "", tc.headers)
			if err != nil {
				t.Fatalf("client.DoWithHeaders(%q, GET) failed: %v", reqURL, err)
			}
			const wantResp = `{"RequestMethod": "GET"}`
			if err := util.JsonEqual(wantResp, string(resp)); err != nil {
				t.Errorf("client.DoWithHeaders(%q, GET) = %q, want JSON %q: %v", reqURL, string(resp), wantResp, err)
			}

			if tc.wantCheck {
				scRequests, err := s.ServiceControlServer.GetRequests(2)
				if err != nil {
					t.Fatalf("s.ServiceControlServer.GetRequests(2) for GET %q failed: %v", reqURL, err)
				}
				if err := utils.VerifyCheckAndReportRequests(scRequests, wantSC); err != nil {
					t.Errorf("utils.VerifyCheckAndReportRequests(GET %q) failed: %v", reqURL, err)
				}
				return
			}

			scRequests, err := s.ServiceControlServer.GetRequests(1)
			if err != nil {
				t.Fatalf("s.ServiceControlServer.GetRequests(1) for GET %q failed: %v", reqURL, err)
			}
			if err := utils.VerifyReportRequest(scRequests[0], wantSC); err != nil {
				t.Errorf("utils.VerifyReportRequest(GET %q) failed: %v", reqURL, err)
			}
		})
	}
}

// TestShadowedWildcardUnauthenticatedRequestsRejected verifies that
// unauthenticated requests matching protected single-segment and multi-segment
// wildcard routes are rejected with HTTP 401 Unauthorized and emit 401 Service
// Control Report requests.
func TestShadowedWildcardUnauthenticatedRequestsRejected(t *testing.T) {
	s := setupShadowEnv(t)

	testCases := []struct {
		name      string
		path      string
		keySuffix string
		headers   map[string]string
		wantOp    string
	}{
		{
			name:   "exact_shadowed_unauthenticated_wildcard",
			path:   "/echoMethod/exact/other-secure-item",
			wantOp: echoV2Service + ".EchoMethodWildcardAuth",
		},
		{
			name:   "single_wildcard_unauthenticated_catch_all",
			path:   "/echoMethod/single/secure/sub/nested",
			wantOp: echoV2Service + ".EchoMethodCatchAllAuth",
		},
		{
			name:   "multi_segment_unauthenticated_private_path",
			path:   "/echoMethod/multi/private/deep/sub/path/resource",
			wantOp: echoV2Service + ".EchoMethodParentWildcardAuth",
		},
		{
			name: "multi_segment_jwt_only_missing_api_key",
			path: "/echoMethod/multi/private/deep/sub/path/resource",
			headers: map[string]string{
				"Authorization": "Bearer " + testdata.FakeCloudTokenMultiAudiences,
			},
			wantOp: echoV2Service + ".EchoMethodParentWildcardAuth",
		},
		{
			name:      "multi_segment_api_key_only_missing_jwt",
			path:      "/echoMethod/multi/private/deep/sub/path/resource",
			keySuffix: "shadow-multi-key-only",
			wantOp:    echoV2Service + ".EchoMethodParentWildcardAuth",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			path := tc.path
			if tc.keySuffix != "" {
				path = fmt.Sprintf("%s?key=%s", tc.path, nextAPIKey(tc.keySuffix))
			}
			reqURL := s.ListenerURL(path)
			_, gotStatus, gotBody, err := utils.DoHTTPNoRedirect(t.Context(), reqURL, http.MethodGet, "", tc.headers)
			if err != nil {
				t.Fatalf("utils.DoHTTPNoRedirect(GET, %q) failed: %v", reqURL, err)
			}
			if gotStatus != http.StatusUnauthorized {
				t.Errorf("utils.DoHTTPNoRedirect(GET, %q) status = %d, want %d (body: %q)", reqURL, gotStatus, http.StatusUnauthorized, gotBody)
			}

			scRequests, err := s.ServiceControlServer.GetRequests(1)
			if err != nil {
				t.Fatalf("s.ServiceControlServer.GetRequests(1) for rejected GET %q failed: %v", reqURL, err)
			}
			wantSC := utils.ServiceControlExpectation{
				OperationName:         tc.wantOp,
				ExpectEmptyConsumerID: true,
				HTTPMethod:            http.MethodGet,
				HTTPStatus:            http.StatusUnauthorized,
				AuthHeader:            components.FakeAccessBearerAuthHeader,
			}
			if err := utils.VerifyReportRequest(scRequests[0], wantSC); err != nil {
				t.Errorf("utils.VerifyReportRequest(GET %q) failed: %v", reqURL, err)
			}
		})
	}
}

type shadowRouteConfig struct {
	publicMethod      string
	publicPattern     string
	protectedMethod   string
	protectedPattern  string
	protectedAudience string
}

var shadowRouteConfigs = []shadowRouteConfig{
	{
		publicMethod:     "EchoMethodPublicExact",
		publicPattern:    "/echoMethod/exact/public",
		protectedMethod:  "EchoMethodWildcardAuth",
		protectedPattern: "/echoMethod/exact/*",
	},
	{
		publicMethod:     "EchoMethodPublicWildcard",
		publicPattern:    "/echoMethod/single/public/*",
		protectedMethod:  "EchoMethodCatchAllAuth",
		protectedPattern: "/echoMethod/single/**",
	},
	{
		publicMethod:      "EchoMethodOpenMultiWildcard",
		publicPattern:     "/echoMethod/multi/open/**",
		protectedMethod:   "EchoMethodParentWildcardAuth",
		protectedPattern:  "/echoMethod/multi/**",
		protectedAudience: "admin.cloud.goog",
	},
}

func setupShadowEnv(t *testing.T) *env.TestEnv {
	t.Helper()
	if sharedShadowEnv != nil {
		return sharedShadowEnv
	}

	s := env.NewTestEnv(platform.TestAPIGWServiceControlShadow, platform.EchoSidecar)

	var (
		methods    []*apipb.Method
		httpRules  []*annotationspb.HttpRule
		authRules  []*confpb.AuthenticationRule
		usageRules []*confpb.UsageRule
	)
	for _, cfg := range shadowRouteConfigs {
		publicSelector := echoV2Service + "." + cfg.publicMethod
		protectedSelector := echoV2Service + "." + cfg.protectedMethod

		methods = append(methods,
			&apipb.Method{Name: cfg.publicMethod},
			&apipb.Method{Name: cfg.protectedMethod},
		)
		httpRules = append(httpRules,
			&annotationspb.HttpRule{
				Selector: publicSelector,
				Pattern:  &annotationspb.HttpRule_Get{Get: cfg.publicPattern},
			},
			&annotationspb.HttpRule{
				Selector: protectedSelector,
				Pattern:  &annotationspb.HttpRule_Get{Get: cfg.protectedPattern},
			},
		)
		if cfg.protectedAudience != "" {
			authRules = append(authRules, &confpb.AuthenticationRule{
				Selector: protectedSelector,
				Requirements: []*confpb.AuthRequirement{
					{
						ProviderId: testdata.GoogleJwtProvider,
						Audiences:  cfg.protectedAudience,
					},
				},
			})
		}
		usageRules = append(usageRules,
			&confpb.UsageRule{
				Selector:               publicSelector,
				AllowUnregisteredCalls: true,
			},
			&confpb.UsageRule{
				Selector:               protectedSelector,
				AllowUnregisteredCalls: false,
			},
		)
	}

	s.AppendAPIs([]*apipb.Api{{
		Name:    echoV2Service,
		Methods: methods,
	}})
	s.AppendHttpRules(httpRules)
	s.OverrideAuthentication(&confpb.Authentication{Rules: authRules})
	s.OverrideUsage(&confpb.Usage{Rules: usageRules})

	if err := s.Setup(utils.CommonArgs()); err != nil {
		env.TearDownAll(t, s)
		t.Fatalf("s.Setup() failed: %v", err)
	}
	sharedShadowEnv = s
	return sharedShadowEnv
}
