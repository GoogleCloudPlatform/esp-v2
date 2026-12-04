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

package components

import (
	"encoding/json"
	"fmt"
)

const (
	// FakeIdentityToken is the default identity token returned by the mock
	// metadata server at util.IdentityTokenPath.
	FakeIdentityToken = fakeIdentityToken
	// FakeBearerAuthHeader is the Authorization header value carrying
	// FakeIdentityToken. Note that fakeToken (served at util.AccessTokenPath)
	// uses the same default mock token value; prefer FakeAccessBearerAuthHeader
	// when asserting outbound Service Control access token headers.
	FakeBearerAuthHeader = "Bearer " + fakeIdentityToken
)

// FakeAccessBearerAuthHeader is the Authorization header value derived from the
// mock metadata server's default access token JSON (fakeToken).
var FakeAccessBearerAuthHeader = mustParseFakeAccessBearerAuthHeader()

func mustParseFakeAccessBearerAuthHeader() string {
	var payload struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
	}
	if err := json.Unmarshal([]byte(fakeToken), &payload); err != nil {
		panic(fmt.Sprintf("failed to parse mock metadata fakeToken: %v", err))
	}
	return payload.TokenType + " " + payload.AccessToken
}

// Close shuts down the underlying HTTP test server if started.
func (m *MockMetadataServer) Close() {
	if m.s != nil {
		m.s.Close()
	}
}
