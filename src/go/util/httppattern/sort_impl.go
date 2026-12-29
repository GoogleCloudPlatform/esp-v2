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
	"sort"
)

// httpPatternTrie store the methods based on the http patterns.
// The implementation is based on
// https://github.com/GoogleCloudPlatform/esp-v2/blob/641ce1d5c177401e424f2b27dd45de1bf797530b/src/api_proxy/path_matcher/path_matcher.h#L1
type httpPatternTrie struct {
	RootPtr     *httpPatternTrieNode
	CustomVerbs map[string]bool
}

type httpPatternTrieNode struct {
	ResultMap map[string]*lookupResult
	Children  map[string]*httpPatternTrieNode
	WildCard  bool
}

type variableBinding struct {
	FieldPath []string
	Value     string
}

type methodData struct {
	*Method
	Variable []*variable
}

type lookupResult struct {
	data       *methodData
	isMultiple bool
}

func newHttpPatternTrie() *httpPatternTrie {
	return &httpPatternTrie{
		RootPtr:     newHttpPatternTrieNode(),
		CustomVerbs: make(map[string]bool),
	}
}

func (h *httpPatternTrie) insert(method *Method) error {
	if method == nil {
		return fmt.Errorf("empty method")
	}
	uriTemplate := method.Pattern.UriTemplate
	httpMethod := method.Pattern.HttpMethod

	if uriTemplate == nil {
		return fmt.Errorf("find nil uriTemplate under operation %s", method.Operation)
	}
	pathInfo := transferFromUriTemplate(uriTemplate)
	methodData := &methodData{
		Method:   method,
		Variable: uriTemplate.Variables,
	}

	if !h.RootPtr.insertPath(pathInfo, httpMethod, methodData, true) {
		return fmt.Errorf("duplicate http pattern `%s %s`", httpMethod, uriTemplate.Origin)
	}

	if uriTemplate.Verb != "" {
		h.CustomVerbs[uriTemplate.Verb] = true
	}

	return nil
}

func newHttpPatternTrieNode() *httpPatternTrieNode {
	return &httpPatternTrieNode{
		ResultMap: make(map[string]*lookupResult),
		Children:  make(map[string]*httpPatternTrieNode),
	}
}

func transferFromUriTemplate(ht *UriTemplate) []string {
	var pathParts []string
	for _, segment := range ht.Segments {
		pathParts = append(pathParts, segment)
	}

	if ht.Verb != "" {
		pathParts = append(pathParts, ht.Verb)
	}

	return pathParts
}

func (hn *httpPatternTrieNode) insertTemplate(pathParts []string, pathPartsIdxCur int, httpMethod string, methodData *methodData, markDuplicate bool) bool {
	if pathPartsIdxCur == len(pathParts) {
		if val, ok := hn.ResultMap[httpMethod]; ok {
			if markDuplicate {
				val.isMultiple = true
			}
			return false
		}
		hn.ResultMap[httpMethod] = &lookupResult{
			data:       methodData,
			isMultiple: false,
		}
		return true
	}

	curSeg := pathParts[pathPartsIdxCur]

	if _, ok := hn.Children[curSeg]; !ok {
		hn.Children[curSeg] = newHttpPatternTrieNode()
	}

	child, _ := hn.Children[curSeg]
	if curSeg == DoubleWildCardKey || curSeg == SingleWildCardKey || curSeg == SingleParameterKey {
		child.WildCard = true
	}

	return child.insertTemplate(pathParts, pathPartsIdxCur+1, httpMethod, methodData, markDuplicate)
}

func (hn *httpPatternTrieNode) insertPath(pathParts []string, httpMethod string, methodData *methodData, markDuplicate bool) bool {
	return hn.insertTemplate(pathParts, 0, httpMethod, methodData, markDuplicate)
}

func (hn *httpPatternTrieNode) appendMethods(result *MethodSlice) {
	// Sort the method in alphabet order to generate deterministic sequence for better unit testing.
	var sortedKeys []string
	// Put the wildcard method in the end.
	var wildMethodResult *lookupResult
	for key, val := range hn.ResultMap {
		if key == HttpMethodWildCard {
			wildMethodResult = val
			continue
		}
		sortedKeys = append(sortedKeys, key)
	}
	sort.Strings(sortedKeys)

	for _, key := range sortedKeys {
		if val, ok := hn.ResultMap[key]; ok {
			result.AppendMethod(val.data.Method)
		}
	}

	// Put the wildcard method in the end.
	if wildMethodResult != nil {
		result.AppendMethod(wildMethodResult.data.Method)
	}
}

func (hn *httpPatternTrieNode) traverseChildren(result *MethodSlice, includeDoubleWildCardSelf bool) {
	var singleParameterChild *httpPatternTrieNode
	var singleWildCardChild *httpPatternTrieNode
	var doubleWildCardChild *httpPatternTrieNode
	var exactMatchChildKeys []string
	for key, child := range hn.Children {
		switch key {
		case SingleParameterKey:
			singleParameterChild = child
		case SingleWildCardKey:
			singleWildCardChild = child
		case DoubleWildCardKey:
			doubleWildCardChild = child
		default:
			exactMatchChildKeys = append(exactMatchChildKeys, key)
		}
	}

	// Visit exact match children first.
	// Sort the child keys to generate deterministic sequence for better unit testing.
	sort.Strings(exactMatchChildKeys)
	for _, key := range exactMatchChildKeys {
		if child, ok := hn.Children[key]; ok {
			child.traverse(result)
		}
	}

	// Visit vague match children after.
	for _, child := range []*httpPatternTrieNode{singleParameterChild, singleWildCardChild} {
		if child != nil {
			child.traverse(result)
		}
	}
	if doubleWildCardChild != nil {
		if includeDoubleWildCardSelf {
			doubleWildCardChild.traverse(result)
		} else {
			doubleWildCardChild.traverseChildren(result, true)
		}
	}
}

// Traverse the httpPatternTrie in matching order and add the visited method in result.
func (hn *httpPatternTrieNode) traverse(result *MethodSlice) {
	// If the current node is a wildcard, its children have higher priority.
	// Because a trailing `**` also matches zero segments, keep a `**` child's own
	// methods after the current node so `/*/**` does not shadow `/*` on bare paths,
	// while still emitting `**` children (such as `/*/**:verb`) before it.
	//
	// For the non-wildcard case, collect the current node then traverse children.
	// ex. /a
	//     /a/b
	if hn.WildCard {
		hn.traverseChildren(result, false)
		hn.appendMethods(result)
		if doubleWildCardChild, ok := hn.Children[DoubleWildCardKey]; ok {
			doubleWildCardChild.appendMethods(result)
		}
	} else {
		hn.appendMethods(result)
		hn.traverseChildren(result, true)
	}
}
