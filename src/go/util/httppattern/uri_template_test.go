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
	"regexp"
	"testing"
)

func TestReplaceVariableFieldInUriTemplateRebuild(t *testing.T) {
	testCases := []string{
		"/shelves/{shelf}/books/{book}",
		"/shelves/**",
		"/**",
		"/*",
		"/a:foo",
		"/a/b/c:foo",
		"/*/**",
		"/a/{a.b.c}",
		"/a/{a.b.c=*}",
		"/a/{b=*}",
		"/a/{b=**}",
		"/a/{b=c/*}",
		"/a/{b=c/*/d}",
		"/a/{b=c/**}",
		"/a/{b=c/**}/d/e",
		"/a/{b=c/*/d}/e",
		"/a/{b=c/*/d}/e:verb",
		"/*:verb",
		"/**:verb",
		"/{a}:verb",
		"/a/b/*:verb",
		"/a/b/**:verb",
		"/a/b/{a}:verb",
		"/{x}",
		"/{x.y.z}",
		"/{x=*}",
		"/{x=a/*}",
		"/{x.y.z=*/a/b}/c",
		"/{x=**}",
		"/{x.y.z=**}",
		"/{x.y.z=a/**/b}",
		"/{x.y.z=a/**/b}/c/d",
		"/{x}:verb",
		"/{x.y.z}:verb",
		"/{x.y.z=*/*}:verb",
		"/{x=**}:myverb",
		"/{x.y.z=**}:myverb",
		"/{x.y.z=a/**/b}:custom",
		"/{x.y.z=a/**/b}/c/d:custom",
		"/",
		"/a/*:verb",
		"/a/**:verb",
		"/a/{b=*}/**:verb",
	}

	uriTemplateStrEqual := func(get string, want string) bool {
		getUriTemplate, _ := ParseUriTemplate(get)
		wantUriTemplate, _ := ParseUriTemplate(want)
		return getUriTemplate.Equal(wantUriTemplate)
	}

	for _, tc := range testCases {
		// Some uri templates are equal in syntax through not equal in string comparison.
		if getUriTemplate, _ := ParseUriTemplate(tc); !uriTemplateStrEqual(getUriTemplate.ExactMatchString(false), tc) {
			t.Errorf("fail to rebuild, want uriTemplate: %s, get uriTemplate: %s", tc, getUriTemplate.ExactMatchString(false))
		}
	}
}

func compareExactMatchString(t *testing.T, uriTemplate *UriTemplate, trailingBackslash bool, wantUriTemplates map[bool]string) {
	got := uriTemplate.ExactMatchString(trailingBackslash)
	want := wantUriTemplates[trailingBackslash]
	if got != want {
		t.Errorf("Want trailing backslash = (%v), got (%v), expected (%v)", trailingBackslash, got, want)
	}
}

func TestTrailingBackSlash(t *testing.T) {
	testCases := []struct {
		desc                                string
		uriTemplate                         string
		wantUriTemplatesByTrailingBackslash map[bool]string
	}{
		{
			desc:        "Exact path outputs in different format",
			uriTemplate: "/book",
			wantUriTemplatesByTrailingBackslash: map[bool]string{
				false: "/book",
				true:  "/book/",
			},
		},
		{
			desc:        "Exact path with variable bindings outputs in different format",
			uriTemplate: "/shelves/{shelf}/books/{book}",
			wantUriTemplatesByTrailingBackslash: map[bool]string{
				false: "/shelves/{shelf=*}/books/{book=*}",
				true:  "/shelves/{shelf=*}/books/{book=*}/",
			},
		},
		{
			desc:        "Exact path with verb outputs in different format",
			uriTemplate: "/book:read",
			wantUriTemplatesByTrailingBackslash: map[bool]string{
				false: "/book:read",
				true:  "/book/:read",
			},
		},
		{
			desc:        "Root path outputs in same format",
			uriTemplate: "/",
			wantUriTemplatesByTrailingBackslash: map[bool]string{
				false: "/",
				true:  "/",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			uriTemplate, err := ParseUriTemplate(tc.uriTemplate)
			if err != nil {
				t.Fatal(err)
			}

			compareExactMatchString(t, uriTemplate, false, tc.wantUriTemplatesByTrailingBackslash)
			compareExactMatchString(t, uriTemplate, true, tc.wantUriTemplatesByTrailingBackslash)
		})
	}
}

func TestReplaceVariableFieldInUriTemplate(t *testing.T) {
	testCases := []struct {
		desc                   string
		uriTemplate            string
		varReplace             map[string]string
		allowTrailingBackslash bool
		wantUriTemplate        string
	}{
		{
			desc:        "replace with {var} syntax",
			uriTemplate: "/shelves/{shelf}/books/{book}",
			varReplace: map[string]string{
				"shelf": "SHELF",
				"book":  "BOOK",
			},
			wantUriTemplate: "/shelves/{SHELF=*}/books/{BOOK=*}",
		},
		{
			desc:        "replace with {var=*} syntax",
			uriTemplate: "/a/{b=*}",
			varReplace: map[string]string{
				"a": "FOO",
				"b": "BAR",
			},
			wantUriTemplate: "/a/{BAR=*}",
		},
		{
			desc:        "replace with {a.b.c=*} syntax",
			uriTemplate: "/a/{a.b.c=*}",
			varReplace: map[string]string{
				"a": "FOO",
				"c": "BAR",
			},
			wantUriTemplate: "/a/{FOO.b.BAR=*}",
		},
		{
			desc:        "replace with {a.b.c=x/**} syntax",
			uriTemplate: "/a/{b.c=x/**}",
			varReplace: map[string]string{
				"b": "FOO",
				"c": "BAR",
			},
			wantUriTemplate: "/a/{FOO.BAR=x/**}",
		},
		{
			desc:        "replace with {a.b.c=x/**} syntax and trailing backslash",
			uriTemplate: "/a/{b.c=x/**}",
			varReplace: map[string]string{
				"b": "FOO",
				"c": "BAR",
			},
			allowTrailingBackslash: true,
			wantUriTemplate:        "/a/{FOO.BAR=x/**}/",
		},
		{
			desc:        "replace with verb syntax",
			uriTemplate: "/a/{b=c/**}:verb",
			varReplace: map[string]string{
				"b": "BAR",
			},
			wantUriTemplate: "/a/{BAR=c/**}:verb",
		},
		{
			desc:        "replace with verb syntax and trailing backslash",
			uriTemplate: "/a/{b=c/**}:verb",
			varReplace: map[string]string{
				"b": "BAR",
			},
			allowTrailingBackslash: true,
			wantUriTemplate:        "/a/{BAR=c/**}/:verb",
		},
		{
			desc:            "test ExactMatchString with variable without wildcard",
			uriTemplate:     "/a/{x=b}",
			wantUriTemplate: "/a/b",
		},
		{
			desc:            "test ExactMatchString with variable without wildcard with multiple segments",
			uriTemplate:     "/a/{x=b/c/d}",
			wantUriTemplate: "/a/b/c/d",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			uriTemplate, _ := ParseUriTemplate(tc.uriTemplate)
			if tc.varReplace != nil {
				uriTemplate.ReplaceVariableField(tc.varReplace)
			}
			if getUriTemplate := uriTemplate.ExactMatchString(tc.allowTrailingBackslash); getUriTemplate != tc.wantUriTemplate {
				t.Errorf("fail to replace variable field, wante uriTemplate: %s, get uriTemplate: %s", tc.wantUriTemplate, getUriTemplate)
			}
		})
	}
}

func TestUriTemplateRegex(t *testing.T) {
	testData := []struct {
		desc                   string
		uri                    string
		includeColonInWildcard bool
		wantMatcher            string
		wantError              string
	}{
		{
			desc:        "No path params",
			uri:         "/shelves",
			wantMatcher: `^/shelves\/?$`,
		},
		{
			desc:        "Path params with fieldpath-only bindings",
			uri:         "/shelves/{shelf_id}/books/{book.id}",
			wantMatcher: `^/shelves/[^\/]+/books/[^\/]+\/?$`,
		},
		{
			desc:        "Path params with fieldpath-only bindings and verb",
			uri:         "/shelves/{shelf_id}/books/{book.id}:checkout",
			wantMatcher: `^/shelves/[^\/]+/books/[^\/]+\/?:checkout$`,
		},
		{
			desc:        "Path param with wildcard segments",
			uri:         "/test/*/test/**",
			wantMatcher: `^/test/[^\/]+/test(?:/.*)?$`,
		},
		{
			desc:        "Path param with wildcard segments and verb",
			uri:         "/test/*/test/**:upload",
			wantMatcher: `^/test/[^\/]+/test(?:/.*)?:upload$`,
		},
		{
			desc:        "Path param with wildcard in segment binding",
			uri:         "/test/{x=*}/test/{y=**}",
			wantMatcher: `^/test/[^\/]+/test(?:/.*)?$`,
		},
		{
			desc:        "Path param with mixed wildcards",
			uri:         "/test/{name=*}/test/**",
			wantMatcher: `^/test/[^\/]+/test(?:/.*)?$`,
		},
		{
			desc:        "Path params with full segment binding",
			uri:         "/v1/{name=books/*}",
			wantMatcher: `^/v1/books/[^\/]+\/?$`,
		},
		{
			desc:        "Path params with multiple field path segment bindings",
			uri:         "/v1/{test=a/b/*}/route/{resource_id=shelves/*/books/**}:upload",
			wantMatcher: `^/v1/a/b/[^\/]+/route/shelves/[^\/]+/books(?:/.*)?:upload$`,
		},
		{
			desc:                   "Path params with multiple field path segment bindings(disallowing colon in wildcard)",
			uri:                    "/v1/{test=a/b/*}/route/{resource_id=shelves/*/books/**}:upload",
			includeColonInWildcard: true,
			wantMatcher:            `^/v1/a/b/[^\/:]+/route/shelves/[^\/:]+/books(?:/[^:]*)?:upload$`,
		},
		{
			desc:        "Trailing double wildcard in variable binding",
			uri:         "/v1/{name=admin/**}",
			wantMatcher: `^/v1/admin(?:/.*)?$`,
		},
		{
			desc:                   "Trailing double wildcard in variable binding(disallowing colon in wildcard)",
			uri:                    "/v1/{name=admin/**}",
			includeColonInWildcard: true,
			wantMatcher:            `^/v1/admin(?:/[^:]*)?$`,
		},
		{
			desc:        "Root double wildcard keeps leading slash",
			uri:         "/**",
			wantMatcher: `^/.*\/?$`,
		},
		{
			desc:        "Root double wildcard with verb keeps leading slash",
			uri:         "/**:upload",
			wantMatcher: `^/.*\/?:upload$`,
		},
		{
			desc:        "Non-trailing double wildcard keeps slash requirement",
			uri:         "/foo/**/bar",
			wantMatcher: `^/foo/.*/bar\/?$`,
		},
		{
			desc:        "Paths with special characters are escaped",
			uri:         "/$discovery",
			wantMatcher: `^/\$discovery\/?$`,
		},
	}

	for _, tc := range testData {
		t.Run(tc.desc, func(t *testing.T) {
			uriTemplate, _ := ParseUriTemplate(tc.uri)
			if uriTemplate == nil {
				t.Fatalf("fail to parse uri template %s", tc.uri)
			}

			if got := uriTemplate.Regex(tc.includeColonInWildcard); tc.wantMatcher != got {
				t.Errorf("Test (%v): \n got %v \nwant %v", tc.desc, got, tc.wantMatcher)
			}
		})
	}
}

func TestUriTemplateRegexDoubleWildcardMatching(t *testing.T) {
	testCases := []struct {
		desc          string
		uri           string
		disallowColon bool
		wantMatch     []string
		wantNoMatch   []string
	}{
		{
			desc:        "trailing double wildcard matches bare prefix",
			uri:         "/v1/{name=admin/**}",
			wantMatch:   []string{"/v1/admin", "/v1/admin/", "/v1/admin/x", "/v1/admin/x/y", "/v1/admin/x:verb"},
			wantNoMatch: []string{"/v1/admi", "/v1/adminx", "/v1/admin:verb", "/v1"},
		},
		{
			desc:          "trailing double wildcard disallowing colon matches bare prefix",
			uri:           "/v1/{name=admin/**}",
			disallowColon: true,
			wantMatch:     []string{"/v1/admin", "/v1/admin/", "/v1/admin/x", "/v1/admin/x/y/"},
			wantNoMatch:   []string{"/v1/admi", "/v1/adminx", "/v1/admin:verb", "/v1/admin/x:verb"},
		},
		{
			desc:        "trailing double wildcard with verb",
			uri:         "/v1/admin/**:upload",
			wantMatch:   []string{"/v1/admin:upload", "/v1/admin/:upload", "/v1/admin/x:upload", "/v1/admin/x/:upload"},
			wantNoMatch: []string{"/v1/admin", "/v1/adminx:upload", "/v1/admin:other"},
		},
		{
			desc:          "trailing double wildcard with verb disallowing colon",
			uri:           "/v1/admin/**:upload",
			disallowColon: true,
			wantMatch:     []string{"/v1/admin:upload", "/v1/admin/:upload", "/v1/admin/x:upload", "/v1/admin/x/:upload"},
			wantNoMatch:   []string{"/v1/admin", "/v1/adminx:upload", "/v1/admin/x:y:upload"},
		},
		{
			desc:        "root double wildcard",
			uri:         "/**",
			wantMatch:   []string{"/", "//", "/a", "/a/b"},
			wantNoMatch: []string{""},
		},
		{
			desc:        "root double wildcard with verb",
			uri:         "/**:upload",
			wantMatch:   []string{"/:upload", "/a:upload"},
			wantNoMatch: []string{":upload", "/"},
		},
		{
			desc:        "non-trailing double wildcard does not collapse slash",
			uri:         "/foo/**/bar",
			wantMatch:   []string{"/foo/x/bar", "/foo/x/y/bar"},
			wantNoMatch: []string{"/foo/bar"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			uriTemplate, err := ParseUriTemplate(tc.uri)
			if err != nil {
				t.Fatalf("ParseUriTemplate(%q) failed: %v", tc.uri, err)
			}
			re := regexp.MustCompile(uriTemplate.Regex(tc.disallowColon))
			for _, path := range tc.wantMatch {
				if !re.MatchString(path) {
					t.Errorf("template %q regex %q did not match %q", tc.uri, re.String(), path)
				}
			}
			for _, path := range tc.wantNoMatch {
				if re.MatchString(path) {
					t.Errorf("template %q regex %q unexpectedly matched %q", tc.uri, re.String(), path)
				}
			}
		})
	}
}
