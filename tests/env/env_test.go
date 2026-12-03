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

package env

import (
	"testing"

	annotationspb "google.golang.org/genproto/googleapis/api/annotations"
	confpb "google.golang.org/genproto/googleapis/api/serviceconfig"
)

func TestAppendHttpRulesAdditiveMerge(t *testing.T) {
	e := &TestEnv{fakeServiceConfig: &confpb.Service{}}
	// First call initializes nil Http and adds the primary rule.
	e.AppendHttpRules([]*annotationspb.HttpRule{
		{
			Selector: "svc.Op",
			Pattern:  &annotationspb.HttpRule_Post{Post: "/v1/items/{id}:registered"},
			Body:     "item",
		},
	})
	// Second call with AdditionalBindings must preserve the original rule and
	// append both the incoming primary pattern and its AdditionalBindings.
	e.AppendHttpRules([]*annotationspb.HttpRule{
		{
			Selector: "svc.Op",
			Pattern:  &annotationspb.HttpRule_Post{Post: "/v1/items/{id}:create"},
			Body:     "item",
			AdditionalBindings: []*annotationspb.HttpRule{
				{
					Pattern: &annotationspb.HttpRule_Post{Post: "/v1/items/{id}:UPPER"},
					Body:    "item",
				},
			},
		},
	})

	if got := len(e.fakeServiceConfig.Http.Rules); got != 1 {
		t.Fatalf("len(Http.Rules) = %d, want 1", got)
	}
	rule := e.fakeServiceConfig.Http.Rules[0]
	if got, want := rule.GetPost(), "/v1/items/{id}:registered"; got != want {
		t.Errorf("primary Post pattern = %q, want %q", got, want)
	}
	if got := len(rule.GetAdditionalBindings()); got != 2 {
		t.Fatalf("len(AdditionalBindings) = %d, want 2", got)
	}
	if got, want := rule.AdditionalBindings[0].GetPost(), "/v1/items/{id}:create"; got != want {
		t.Errorf("AdditionalBindings[0].Post = %q, want %q", got, want)
	}
	if got, want := rule.AdditionalBindings[1].GetPost(), "/v1/items/{id}:UPPER"; got != want {
		t.Errorf("AdditionalBindings[1].Post = %q, want %q", got, want)
	}
}
