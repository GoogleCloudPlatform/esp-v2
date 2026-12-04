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

// Package apigw_service_control_apikey_test tests ESPv2 API Gateway API key
// extraction precedence, custom SystemParameters locations, and malformed key
// rejection with Service Control Check and Report enforcement.
package apigw_service_control_apikey_test

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/GoogleCloudPlatform/esp-v2/src/go/util"
	"github.com/GoogleCloudPlatform/esp-v2/tests/endpoints/echo/client"
	"github.com/GoogleCloudPlatform/esp-v2/tests/env"
	"github.com/GoogleCloudPlatform/esp-v2/tests/env/platform"
	"github.com/GoogleCloudPlatform/esp-v2/tests/utils"

	scpb "cloud.google.com/go/servicecontrol/apiv1/servicecontrolpb"
	annotationspb "google.golang.org/genproto/googleapis/api/annotations"
	confpb "google.golang.org/genproto/googleapis/api/serviceconfig"
	apipb "google.golang.org/genproto/protobuf/api"
)

const echoV2Service = "2.echo_api_endpoints_cloudesf_testing_cloud_goog"

var (
	sharedAPIKeyEnv *env.TestEnv
	apiKeySeq       atomic.Int64
)

// TestMain runs the package tests and tears down the shared test environment.
func TestMain(m *testing.M) {
	code := m.Run()
	tearDownSharedEnvs(nil)
	os.Exit(code)
}

// TestExactCombinedAPIKey verifies default query-over-header API key
// precedence (?key= over x-api-key) and Service Control Check and Report
// enforcement on an exact GET route (/echoMethod/exactkey).
func TestExactCombinedAPIKey(t *testing.T) {
	s := setupAPIKeyEnv(t)

	const wantOp = echoV2Service + ".EchoMethodExactKey"
	queryKey := nextAPIKey("query-api-key-65")
	headerKey := nextAPIKey("header-api-key-65")

	reqURL := s.ListenerURL("/echoMethod/exactkey?key=" + queryKey)
	headers := map[string]string{
		"x-api-key": headerKey,
	}
	resp, err := client.DoWithHeaders(reqURL, http.MethodGet, "", headers)
	if err != nil {
		t.Fatalf("client.DoWithHeaders(%q, GET) failed: %v", reqURL, err)
	}
	const wantResp = `{"RequestMethod": "GET"}`
	if err := util.JsonEqual(wantResp, string(resp)); err != nil {
		t.Errorf("client.DoWithHeaders(%q, GET) = %q, want JSON %q: %v", reqURL, string(resp), wantResp, err)
	}

	scRequests, err := s.ServiceControlServer.GetRequests(2)
	if err != nil {
		t.Fatalf("s.ServiceControlServer.GetRequests(2) failed: %v", err)
	}
	wantSC := utils.ServiceControlExpectation{
		OperationName: wantOp,
		ConsumerID:    "api_key:" + queryKey,
		HTTPMethod:    http.MethodGet,
		HTTPStatus:    http.StatusOK,
	}
	if err := utils.VerifyCheckAndReportRequests(scRequests, wantSC); err != nil {
		t.Errorf("utils.VerifyCheckAndReportRequests(GET %q) failed: %v", reqURL, err)
	}
}

// TestSingleWildcardCombinedAPIKey verifies default query-over-header API key
// precedence (?key= over x-api-key) and Service Control Check and Report
// enforcement on a single-segment wildcard GET route (/echoMethod/*).
func TestSingleWildcardCombinedAPIKey(t *testing.T) {
	s := setupAPIKeyEnv(t)

	const wantOp = echoV2Service + ".EchoMethodSingleWildcardKey"
	queryKey := nextAPIKey("query-api-key-66")
	headerKey := nextAPIKey("header-api-key-66")

	reqURL := s.ListenerURL("/echoMethod/wildcard-item-66?key=" + queryKey)
	headers := map[string]string{
		"x-api-key": headerKey,
	}
	resp, err := client.DoWithHeaders(reqURL, http.MethodGet, "", headers)
	if err != nil {
		t.Fatalf("client.DoWithHeaders(%q, GET) failed: %v", reqURL, err)
	}
	const wantResp = `{"RequestMethod": "GET"}`
	if err := util.JsonEqual(wantResp, string(resp)); err != nil {
		t.Errorf("client.DoWithHeaders(%q, GET) = %q, want JSON %q: %v", reqURL, string(resp), wantResp, err)
	}

	scRequests, err := s.ServiceControlServer.GetRequests(2)
	if err != nil {
		t.Fatalf("s.ServiceControlServer.GetRequests(2) failed: %v", err)
	}
	wantSC := utils.ServiceControlExpectation{
		OperationName: wantOp,
		ConsumerID:    "api_key:" + queryKey,
		HTTPMethod:    http.MethodGet,
		HTTPStatus:    http.StatusOK,
	}
	if err := utils.VerifyCheckAndReportRequests(scRequests, wantSC); err != nil {
		t.Errorf("utils.VerifyCheckAndReportRequests(GET %q) failed: %v", reqURL, err)
	}
}

// TestMultiSegmentWildcardCombinedAPIKey verifies default query-over-header
// API key precedence (?key= over x-api-key) and Service Control Check and
// Report enforcement on a multi-segment wildcard GET route (/dynamicrouting/**).
func TestMultiSegmentWildcardCombinedAPIKey(t *testing.T) {
	s := setupAPIKeyEnv(t)

	const wantOp = echoV2Service + ".DynamicRoutingMultiWildcardKey"
	queryKey := nextAPIKey("query-api-key-67")
	headerKey := nextAPIKey("header-api-key-67")

	reqPath := "/dynamicrouting/deep/nested/sub/resource?key=" + queryKey
	reqURL := s.ListenerURL(reqPath)
	headers := map[string]string{
		"x-api-key": headerKey,
	}
	resp, err := client.DoWithHeaders(reqURL, http.MethodGet, "", headers)
	if err != nil {
		t.Fatalf("client.DoWithHeaders(%q, GET) failed: %v", reqURL, err)
	}
	wantResp := fmt.Sprintf(`{"RequestURI": %q}`, reqPath)
	if err := util.JsonEqual(wantResp, string(resp)); err != nil {
		t.Errorf("client.DoWithHeaders(%q, GET) = %q, want JSON %q: %v", reqURL, string(resp), wantResp, err)
	}

	scRequests, err := s.ServiceControlServer.GetRequests(2)
	if err != nil {
		t.Fatalf("s.ServiceControlServer.GetRequests(2) failed: %v", err)
	}
	wantSC := utils.ServiceControlExpectation{
		OperationName: wantOp,
		ConsumerID:    "api_key:" + queryKey,
		HTTPMethod:    http.MethodGet,
		HTTPStatus:    http.StatusOK,
	}
	if err := utils.VerifyCheckAndReportRequests(scRequests, wantSC); err != nil {
		t.Errorf("utils.VerifyCheckAndReportRequests(GET %q) failed: %v", reqURL, err)
	}
}

// TestMultiSegmentWildcardNonStandardCombinedAPIKey verifies default
// query-over-header API key precedence (?key= over x-api-key) and Service
// Control enforcement on a multi-segment wildcard OPTIONS route
// (/bearertoken/**).
func TestMultiSegmentWildcardNonStandardCombinedAPIKey(t *testing.T) {
	s := setupAPIKeyEnv(t)

	const wantOp = echoV2Service + ".BearerTokenMultiWildcardOptionsKey"
	queryKey := nextAPIKey("query-api-key-71")
	headerKey := nextAPIKey("header-api-key-71")

	reqPath := "/bearertoken/deep/nested/item-71?key=" + queryKey
	reqURL := s.ListenerURL(reqPath)
	headers := map[string]string{
		"x-api-key": headerKey,
	}
	resp, err := client.DoWithHeaders(reqURL, http.MethodOptions, "", headers)
	if err != nil {
		t.Fatalf("client.DoWithHeaders(%q, OPTIONS) failed: %v", reqURL, err)
	}
	wantResp := fmt.Sprintf(`{"Authorization": "", "RequestURI": %q}`, reqPath)
	if err := util.JsonEqual(wantResp, string(resp)); err != nil {
		t.Errorf("client.DoWithHeaders(%q, OPTIONS) = %q, want JSON %q: %v", reqURL, string(resp), wantResp, err)
	}

	scRequests, err := s.ServiceControlServer.GetRequests(2)
	if err != nil {
		t.Fatalf("s.ServiceControlServer.GetRequests(2) failed: %v", err)
	}
	wantSC := utils.ServiceControlExpectation{
		OperationName: wantOp,
		ConsumerID:    "api_key:" + queryKey,
		HTTPMethod:    http.MethodOptions,
		HTTPStatus:    http.StatusOK,
	}
	if err := utils.VerifyCheckAndReportRequests(scRequests, wantSC); err != nil {
		t.Errorf("utils.VerifyCheckAndReportRequests(OPTIONS %q) failed: %v", reqURL, err)
	}
}

// TestXGoogAPIKeyLocation verifies that x-goog-api-key is not among ESPv2's
// default API key locations (query:key, query:api_key, header:x-api-key) and
// is only extracted when explicitly configured in SystemParameters.
func TestXGoogAPIKeyLocation(t *testing.T) {
	s := setupAPIKeyEnv(t)

	t.Run("unconfigured_ignored", func(t *testing.T) {
		const wantOp = echoV2Service + ".EchoMethodExactKey"
		reqURL := s.ListenerURL("/echoMethod/exactkey")
		headers := map[string]string{
			"x-goog-api-key": nextAPIKey("ignored-goog-key"),
		}
		_, gotStatus, gotBody, err := utils.DoHTTP(t.Context(), reqURL, http.MethodGet, "", headers)
		if err != nil {
			t.Fatalf("utils.DoHTTP(GET %q) failed: %v", reqURL, err)
		}
		if gotStatus != http.StatusUnauthorized {
			t.Errorf("utils.DoHTTP(GET %q) status = %d (body %q), want %d", reqURL, gotStatus, gotBody, http.StatusUnauthorized)
		}
		if wantSubstr := "Method doesn't allow unregistered callers"; !strings.Contains(gotBody, wantSubstr) {
			t.Errorf("utils.DoHTTP(GET %q) body = %q, want substring %q", reqURL, gotBody, wantSubstr)
		}

		scRequests, err := s.ServiceControlServer.GetRequests(1)
		if err != nil {
			t.Fatalf("s.ServiceControlServer.GetRequests(1) failed: %v", err)
		}
		wantSC := utils.ServiceControlExpectation{
			OperationName:         wantOp,
			ExpectEmptyConsumerID: true,
			HTTPMethod:            http.MethodGet,
			HTTPStatus:            http.StatusUnauthorized,
		}
		if err := utils.VerifyReportRequest(scRequests[0], wantSC); err != nil {
			t.Errorf("utils.VerifyReportRequest(GET %q) failed: %v", reqURL, err)
		}
	})

	t.Run("configured_extracted", func(t *testing.T) {
		const wantOp = echoV2Service + ".EchoMethodCustomGoogKey"
		apiKey := nextAPIKey("custom-goog-key")
		reqURL := s.ListenerURL("/echoMethod/custom-goog-key")
		headers := map[string]string{
			"x-goog-api-key": apiKey,
		}
		resp, err := client.DoWithHeaders(reqURL, http.MethodGet, "", headers)
		if err != nil {
			t.Fatalf("client.DoWithHeaders(%q, GET) failed: %v", reqURL, err)
		}
		const wantResp = `{"RequestMethod": "GET"}`
		if err := util.JsonEqual(wantResp, string(resp)); err != nil {
			t.Errorf("client.DoWithHeaders(%q, GET) = %q, want JSON %q: %v", reqURL, string(resp), wantResp, err)
		}

		scRequests, err := s.ServiceControlServer.GetRequests(2)
		if err != nil {
			t.Fatalf("s.ServiceControlServer.GetRequests(2) failed: %v", err)
		}
		wantSC := utils.ServiceControlExpectation{
			OperationName: wantOp,
			ConsumerID:    "api_key:" + apiKey,
			HTTPMethod:    http.MethodGet,
			HTTPStatus:    http.StatusOK,
		}
		if err := utils.VerifyCheckAndReportRequests(scRequests, wantSC); err != nil {
			t.Errorf("utils.VerifyCheckAndReportRequests(GET %q) failed: %v", reqURL, err)
		}
	})
}

// TestMalformedAPIKey verifies that a malformed API key string is forwarded
// verbatim in CheckRequest.Operation.ConsumerId, rejected with 400 Bad Request
// when Service Control returns API_KEY_INVALID, and reported with HTTP 400.
func TestMalformedAPIKey(t *testing.T) {
	s := setupAPIKeyEnv(t)

	const wantOp = echoV2Service + ".EchoMethodMalformedKey"
	apiKey := nextAPIKey("corrupted!!!@@@key")

	// Restore the default OK CheckResponse so subsequent tests sharing this
	// environment are unaffected.
	defer s.ServiceControlServer.SetCheckResponse(defaultOKCheckResponse())
	s.ServiceControlServer.SetCheckResponse(&scpb.CheckResponse{
		CheckErrors: []*scpb.CheckError{
			{
				Code:   scpb.CheckError_API_KEY_INVALID,
				Detail: "API key not valid. Please pass a valid API key.",
			},
		},
	})

	reqURL := s.ListenerURL("/echoMethod/malformed-key?key=" + apiKey)
	_, gotStatus, gotBody, err := utils.DoHTTP(t.Context(), reqURL, http.MethodGet, "", nil)
	if err != nil {
		t.Fatalf("utils.DoHTTP(GET %q) failed: %v", reqURL, err)
	}
	// ESPv2 maps CheckError_API_KEY_INVALID to INVALID_ARGUMENT
	// (HTTP 400 Bad Request).
	if gotStatus != http.StatusBadRequest {
		t.Errorf("utils.DoHTTP(GET %q) status = %d (body %q), want %d", reqURL, gotStatus, gotBody, http.StatusBadRequest)
	}
	if wantSubstr := "API key not valid"; !strings.Contains(gotBody, wantSubstr) {
		t.Errorf("utils.DoHTTP(GET %q) body = %q, want substring %q", reqURL, gotBody, wantSubstr)
	}

	scRequests, err := s.ServiceControlServer.GetRequests(2)
	if err != nil {
		t.Fatalf("s.ServiceControlServer.GetRequests(2) failed: %v", err)
	}
	wantCheck := utils.ServiceControlExpectation{
		OperationName: wantOp,
		ConsumerID:    "api_key:" + apiKey,
	}
	if err := utils.VerifyCheckRequest(scRequests[0], wantCheck); err != nil {
		t.Errorf("utils.VerifyCheckRequest(GET %q) failed: %v", reqURL, err)
	}
	wantReport := utils.ServiceControlExpectation{
		OperationName:         wantOp,
		ExpectEmptyConsumerID: true,
		HTTPMethod:            http.MethodGet,
		HTTPStatus:            http.StatusBadRequest,
	}
	if err := utils.VerifyReportRequest(scRequests[1], wantReport); err != nil {
		t.Errorf("utils.VerifyReportRequest(GET %q) failed: %v", reqURL, err)
	}
}

func nextAPIKey(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, apiKeySeq.Add(1))
}

func defaultOKCheckResponse() *scpb.CheckResponse {
	return &scpb.CheckResponse{
		CheckInfo: &scpb.CheckResponse_CheckInfo{
			ConsumerInfo: &scpb.CheckResponse_ConsumerInfo{
				ProjectNumber:  123456,
				ConsumerNumber: 123456,
				Type:           scpb.CheckResponse_ConsumerInfo_PROJECT,
			},
		},
	}
}

func tearDownSharedEnvs(t *testing.T) {
	if t != nil {
		t.Helper()
	}
	envs := []*env.TestEnv{sharedAPIKeyEnv}
	sharedAPIKeyEnv = nil
	env.TearDownAll(t, envs...)
}

func setupAPIKeyEnv(t *testing.T) *env.TestEnv {
	t.Helper()
	if sharedAPIKeyEnv != nil {
		return sharedAPIKeyEnv
	}

	s := env.NewTestEnv(platform.TestAPIGWServiceControlAPIKey, platform.EchoSidecar)
	s.AppendAPIs([]*apipb.Api{
		{
			Name: echoV2Service,
			Methods: []*apipb.Method{
				{Name: "EchoMethodExactKey"},
				{Name: "EchoMethodCustomGoogKey"},
				{Name: "EchoMethodMalformedKey"},
				{Name: "EchoMethodSingleWildcardKey"},
				{Name: "DynamicRoutingMultiWildcardKey"},
				{Name: "BearerTokenMultiWildcardOptionsKey"},
			},
		},
	})
	s.AppendHttpRules([]*annotationspb.HttpRule{
		{
			Selector: echoV2Service + ".EchoMethodExactKey",
			Pattern: &annotationspb.HttpRule_Get{
				Get: "/echoMethod/exactkey",
			},
		},
		{
			Selector: echoV2Service + ".EchoMethodCustomGoogKey",
			Pattern: &annotationspb.HttpRule_Get{
				Get: "/echoMethod/custom-goog-key",
			},
		},
		{
			Selector: echoV2Service + ".EchoMethodMalformedKey",
			Pattern: &annotationspb.HttpRule_Get{
				Get: "/echoMethod/malformed-key",
			},
		},
		{
			Selector: echoV2Service + ".EchoMethodSingleWildcardKey",
			Pattern: &annotationspb.HttpRule_Get{
				Get: "/echoMethod/*",
			},
		},
		{
			Selector: echoV2Service + ".DynamicRoutingMultiWildcardKey",
			Pattern: &annotationspb.HttpRule_Get{
				Get: "/dynamicrouting/**",
			},
		},
		{
			Selector: echoV2Service + ".BearerTokenMultiWildcardOptionsKey",
			Pattern: &annotationspb.HttpRule_Custom{
				Custom: &annotationspb.CustomHttpPattern{
					Kind: http.MethodOptions,
					Path: "/bearertoken/**",
				},
			},
		},
	})
	// Configure x-goog-api-key only on EchoMethodCustomGoogKey; all other
	// selectors keep ESPv2's default locations (query:key, query:api_key,
	// header:x-api-key).
	s.OverrideSystemParameters(&confpb.SystemParameters{
		Rules: []*confpb.SystemParameterRule{
			{
				Selector: echoV2Service + ".EchoMethodCustomGoogKey",
				Parameters: []*confpb.SystemParameter{
					{
						Name:       "api_key",
						HttpHeader: "x-goog-api-key",
					},
				},
			},
		},
	})

	if err := s.Setup(utils.CommonArgs()); err != nil {
		env.TearDownAll(t, s)
		t.Fatalf("s.Setup() failed: %v", err)
	}
	sharedAPIKeyEnv = s
	return sharedAPIKeyEnv
}
