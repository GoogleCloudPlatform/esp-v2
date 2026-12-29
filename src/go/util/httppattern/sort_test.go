// Copyright 2019 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package httppattern

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

func parsePattern(pattern string) (string, string) {
	s := strings.Split(pattern, " ")
	return s[0], s[1]
}

func TestSortDuplicateHttpPattern(t *testing.T) {
	testCases := []struct {
		desc         string
		httpPatterns []string
		wantError    string
	}{
		{
			desc: "duplicate in constant segments",
			httpPatterns: []string{
				"GET /foo/bar",
				"GET /foo/bar",
			},
			wantError: "operation has duplicate http pattern `GET /foo/bar`",
		},
		{
			desc: "duplicate in variable segments",
			httpPatterns: []string{
				"GET /a/{id=*}",
				"GET /a/{name=*}",
			},
			wantError: "operation has duplicate http pattern `GET /a/{name=*}`",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {

			methods := &MethodSlice{}
			for _, hp := range tc.httpPatterns {
				httpMethod, uriTemplate := parsePattern(hp)
				u, _ := ParseUriTemplate(uriTemplate)
				methods.AppendMethod(&Method{
					Pattern: &Pattern{
						HttpMethod:  httpMethod,
						UriTemplate: u,
					},
					Operation: "operation",
				})
			}

			if err := Sort(methods); err != nil {
				if err.Error() != tc.wantError {
					t.Errorf("expect inserting http pattern error: %s, but get error: %v", tc.wantError, err)
				}
			} else {
				t.Errorf("expect inserting http pattern error: %s, but get success", tc.wantError)
			}
		})
	}
}

func TestSort(t *testing.T) {
	testCases := []struct {
		desc              string
		httpPatterns      []string
		sortedHttpPattern []string
	}{
		{
			desc: "wildcard prefix",
			httpPatterns: []string{
				"GET /**",
				"GET /**/a",
				"GET /**:verb",
			},
			sortedHttpPattern: []string{
				"GET /**/a",
				"GET /**:verb",
				"GET /**",
			},
		},
		{
			desc: "constant prefix",
			httpPatterns: []string{
				"GET /foo",
				"GET /foo/a",
				"GET /foo:verb",
			},
			sortedHttpPattern: []string{
				"GET /foo",
				"GET /foo/a",
				"GET /foo:verb",
			},
		},
		{
			desc: "root prefix",
			httpPatterns: []string{
				"GET /",
				"GET /**",
				"GET /foo",
			},
			sortedHttpPattern: []string{
				"GET /",
				"GET /foo",
				"GET /**",
			},
		},
		{
			desc: "constant with wildcard",
			httpPatterns: []string{
				"GET /a/**/b/c",
				"GET /a/**/b",
				"GET /a/**",
				"GET /a/*/b/c",
				"GET /a/*/b",
				"GET /a/*",
				"GET /a/x/b/c",
				"GET /a/x/b",
				"GET /a/x",
				"GET /a",
			},
			sortedHttpPattern: []string{
				"GET /a",
				"GET /a/x",
				"GET /a/x/b",
				"GET /a/x/b/c",
				"GET /a/*/b",
				"GET /a/*/b/c",
				"GET /a/*",
				"GET /a/**/b",
				"GET /a/**/b/c",
				"GET /a/**",
			},
		},
		{
			desc: "various variable bindings",
			httpPatterns: []string{
				"GET /a/{x}/c/d/e",
				"GET /{x=a/*}/b/{y=*}/c",
				"GET /a/{x=b/*}/{y=d/**}",
				"GET /alpha/{x=*}/beta/{y=**}/gamma",
				"GET /{x=*}/a",
				"GET /{x=**}/a/b",
				"GET /a/b/{x=*}",
				"GET /a/b/c/{x=**}",
				"GET /{x=*}/d/e/f/{y=**}",
			},
			sortedHttpPattern: []string{
				"GET /a/b/c/{x=**}",
				"GET /a/{x=b/*}/{y=d/**}",
				"GET /a/b/{x=*}",
				"GET /{x=a/*}/b/{y=*}/c",
				"GET /a/{x=*}/c/d/e",
				"GET /alpha/{x=*}/beta/{y=**}/gamma",
				"GET /{x=*}/a",
				"GET /{x=*}/d/e/f/{y=**}",
				"GET /{x=**}/a/b",
			},
		},
		{
			desc: "variable bindings with/without verb",
			httpPatterns: []string{
				"GET /a/{y=*}:verb",
				"GET /a/{y=d/**}:verb",
				"GET /{x=*}/a:verb",
				"GET /{x=**}/b:verb",
				"GET /g/{x=**}/h:verb",
				"GET /a/{y=*}",
				"GET /a/{y=d/**}",
				"GET /{x=*}/a",
				"GET /{x=**}/b",
				"GET /g/{x=**}/h",
			},
			sortedHttpPattern: []string{
				"GET /a/{y=d/**}:verb",
				"GET /a/{y=d/**}",
				"GET /a/{y=*}:verb",
				"GET /a/{y=*}",
				"GET /g/{x=**}/h",
				"GET /g/{x=**}/h:verb",
				"GET /{x=*}/a",
				"GET /{x=*}/a:verb",
				"GET /{x=**}/b",
				"GET /{x=**}/b:verb",
			},
		},
		{
			// This is not required. Only for unit test.
			desc: "deterministic order of http methods",
			httpPatterns: []string{
				"GET /a",
				"PUT /a",
				"DELETE /a",
				"POST /a",
				"* /a",
			},
			sortedHttpPattern: []string{
				"DELETE /a",
				"GET /a",
				"POST /a",
				"PUT /a",
				"* /a",
			},
		},
		{
			// This is not required. Only for unit test.
			desc: "deterministic order of exact match url template",
			httpPatterns: []string{
				"GET /b/c/a",
				"GET /b/a/c",
				"GET /a/b/c",
				"GET /a/c/b",
			},
			sortedHttpPattern: []string{
				"GET /a/b/c",
				"GET /a/c/b",
				"GET /b/a/c",
				"GET /b/c/a",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			methods := &MethodSlice{}
			for _, hp := range tc.httpPatterns {
				httpMethod, uriTemplate := parsePattern(hp)
				u, _ := ParseUriTemplate(uriTemplate)
				methods.AppendMethod(&Method{
					Pattern: &Pattern{
						HttpMethod:  httpMethod,
						UriTemplate: u,
					},
				})
			}

			if err := Sort(methods); err != nil {
				t.Fatalf("fail to sort the methods with error: %v", err)
			}

			for idx, r := range *methods {
				if getHttpPattern := fmt.Sprintf("%s %s", r.HttpMethod, r.UriTemplate.ExactMatchString(false)); getHttpPattern != tc.sortedHttpPattern[idx] {
					t.Errorf("expect http pattern: % s, get http pattern: %s", tc.sortedHttpPattern[idx], getHttpPattern)
				}
			}
		})
	}
}

func TestSortVerbNotShadowedByWildcard(t *testing.T) {
	testCases := []struct {
		desc            string
		httpPatterns    []string
		wantSortedOrder []string
		probePath       string
		wantMatched     string
	}{
		{
			desc: "single wildcard with and without verb",
			httpPatterns: []string{
				"GET /a/{x=*}",
				"GET /a/{x=*}:act",
			},
			wantSortedOrder: []string{
				"GET /a/{x=*}:act",
				"GET /a/{x=*}",
			},
			probePath:   "/a/item1:act",
			wantMatched: "GET /a/{x=*}:act",
		},
		{
			desc: "root single parameter with and without verb",
			httpPatterns: []string{
				"POST /{x}",
				"POST /{x}:cancel",
			},
			wantSortedOrder: []string{
				"POST /{x=*}:cancel",
				"POST /{x=*}",
			},
			probePath:   "/order123:cancel",
			wantMatched: "POST /{x=*}:cancel",
		},
		{
			desc: "double wildcard with literal segment and verb",
			httpPatterns: []string{
				"GET /a/{x=**}/b",
				"GET /a/{x=**}/b:act",
			},
			wantSortedOrder: []string{
				"GET /a/{x=**}/b",
				"GET /a/{x=**}/b:act",
			},
			probePath:   "/a/foo/b:act",
			wantMatched: "GET /a/{x=**}/b:act",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			methods := &MethodSlice{}
			for _, hp := range tc.httpPatterns {
				httpMethod, uriTemplate := parsePattern(hp)
				u, err := ParseUriTemplate(uriTemplate)
				if err != nil {
					t.Fatalf("ParseUriTemplate(%q) failed: %v", uriTemplate, err)
				}
				methods.AppendMethod(&Method{
					Pattern: &Pattern{
						HttpMethod:  httpMethod,
						UriTemplate: u,
					},
				})
			}

			if err := Sort(methods); err != nil {
				t.Fatalf("Sort failed: %v", err)
			}

			for idx, m := range *methods {
				got := fmt.Sprintf("%s %s", m.HttpMethod, m.UriTemplate.ExactMatchString(false))
				if got != tc.wantSortedOrder[idx] {
					t.Errorf("index %d: want %q, got %q", idx, tc.wantSortedOrder[idx], got)
				}
			}

			// Verify first-match-wins Envoy SafeRegex evaluation on probePath
			// with default disallowColonInWildcardPathSegment = false.
			var firstMatched string
			for _, m := range *methods {
				re := regexp.MustCompile(m.UriTemplate.Regex(false))
				if re.MatchString(tc.probePath) {
					firstMatched = fmt.Sprintf("%s %s", m.HttpMethod, m.UriTemplate.ExactMatchString(false))
					break
				}
			}
			if firstMatched != tc.wantMatched {
				t.Errorf("probePath %q first matched route %q, want %q", tc.probePath, firstMatched, tc.wantMatched)
			}
		})
	}
}

func TestSortTrailingDoubleWildcardPrecedence(t *testing.T) {
	testCases := []struct {
		desc         string
		httpPatterns []string
		probes       map[string]string
	}{
		{
			desc: "literal prefix with double wildcard beats single wildcard on bare prefix",
			httpPatterns: []string{
				"GET /v1/{name}",
				"GET /v1/{name=admin/**}",
			},
			probes: map[string]string{
				"/v1/admin":   "GET /v1/{name=admin/**}",
				"/v1/admin/x": "GET /v1/{name=admin/**}",
				"/v1/adminx":  "GET /v1/{name=*}",
				"/v1/other":   "GET /v1/{name=*}",
			},
		},
		{
			desc: "nested wildcard and double wildcard binding beat single wildcard",
			httpPatterns: []string{
				"GET /v1/{kind}/{name}",
				"GET /v1/{kind}/admin/{name=**}",
			},
			probes: map[string]string{
				"/v1/a/admin":   "GET /v1/{kind=*}/admin/{name=**}",
				"/v1/a/admin/x": "GET /v1/{kind=*}/admin/{name=**}",
				"/v1/a/other":   "GET /v1/{kind=*}/{name=*}",
			},
		},
		{
			desc: "specific double wildcard beats broader double wildcard",
			httpPatterns: []string{
				"GET /v1/{name=**}",
				"GET /v1/{name=admin/**}",
			},
			probes: map[string]string{
				"/v1/admin":   "GET /v1/{name=admin/**}",
				"/v1/admin/x": "GET /v1/{name=admin/**}",
				"/v1":         "GET /v1/{name=**}",
				"/v1/other":   "GET /v1/{name=**}",
			},
		},
		{
			desc: "exact literal route beats trailing double wildcard on bare prefix",
			httpPatterns: []string{
				"GET /v1/admin",
				"GET /v1/admin/**",
			},
			probes: map[string]string{
				"/v1/admin":   "GET /v1/admin",
				"/v1/admin/x": "GET /v1/admin/**",
			},
		},
		{
			desc: "single wildcard is not shadowed by child trailing double wildcard on bare prefix",
			httpPatterns: []string{
				"GET /v1/{name}",
				"GET /v1/{name}/**",
				"GET /v1/{name}/**:act",
			},
			probes: map[string]string{
				"/v1/foo:act":     "GET /v1/{name=*}/**:act",
				"/v1/foo/bar:act": "GET /v1/{name=*}/**:act",
				"/v1/foo":         "GET /v1/{name=*}",
				"/v1/foo/bar":     "GET /v1/{name=*}/**",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			methods := &MethodSlice{}
			for _, hp := range tc.httpPatterns {
				httpMethod, uriTemplate := parsePattern(hp)
				u, err := ParseUriTemplate(uriTemplate)
				if err != nil {
					t.Fatalf("ParseUriTemplate(%q) failed: %v", uriTemplate, err)
				}
				methods.AppendMethod(&Method{
					Pattern: &Pattern{
						HttpMethod:  httpMethod,
						UriTemplate: u,
					},
				})
			}

			if err := Sort(methods); err != nil {
				t.Fatalf("Sort failed: %v", err)
			}

			for _, disallowColon := range []bool{false, true} {
				for probePath, wantMatched := range tc.probes {
					var firstMatched string
					for _, m := range *methods {
						re := regexp.MustCompile(m.UriTemplate.Regex(disallowColon))
						if re.MatchString(probePath) {
							firstMatched = fmt.Sprintf("%s %s", m.HttpMethod, m.UriTemplate.ExactMatchString(false))
							break
						}
					}
					if firstMatched != wantMatched {
						t.Errorf("disallowColon=%v path=%q: got %q, want %q", disallowColon, probePath, firstMatched, wantMatched)
					}
				}
			}
		})
	}
}
