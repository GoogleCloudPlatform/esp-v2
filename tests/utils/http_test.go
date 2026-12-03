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

package utils

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
)

func TestDoRawPathHTTPPreservesWireTarget(t *testing.T) {
	tests := []struct {
		name      string
		rawTarget string
	}{
		{name: "double_slash_escaped_slash", rawTarget: "//v1/a%2Fb"},
		{name: "double_slash_escaped_slash_with_query", rawTarget: "//v1/a%2Fb?k=v%201"},
		{name: "double_slash_malformed_percent", rawTarget: "//v1/a%ZZb"},
		{name: "double_slash_empty_query", rawTarget: "//v1/a%2Fb?"},
		{name: "single_slash_escaped_slash", rawTarget: "/v1/a%2Fb"},
		{name: "raw_utf8_nfc", rawTarget: "/v1/items/caf\xc3\xa9"},
		{name: "raw_utf8_nfd", rawTarget: "/v1/items/cafe\xcc\x81"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatalf("net.Listen() failed: %v", err)
			}
			defer ln.Close()

			gotTargetCh := make(chan string, 1)
			go func() {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				defer conn.Close()
				r := bufio.NewReader(conn)
				reqLine, err := r.ReadString('\n')
				if err != nil {
					return
				}
				parts := strings.Split(strings.TrimRight(reqLine, "\r\n"), " ")
				if len(parts) >= 2 {
					gotTargetCh <- parts[1]
				}
				// Drain request headers until blank line.
				for {
					line, err := r.ReadString('\n')
					if err != nil || line == "\r\n" || line == "\n" {
						break
					}
				}
				_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok")
			}()

			_, status, body, err := DoRawPathHTTP(t.Context(), ln.Addr().String(), http.MethodGet, tc.rawTarget, "", nil)
			if err != nil {
				t.Fatalf("DoRawPathHTTP(%q) failed: %v", tc.rawTarget, err)
			}
			if status != http.StatusOK || body != "ok" {
				t.Errorf("DoRawPathHTTP(%q) = (%d, %q), want (200, %q)", tc.rawTarget, status, body, "ok")
			}
			gotTarget := <-gotTargetCh
			if gotTarget != tc.rawTarget {
				t.Errorf("DoRawPathHTTP(%q) wire request target = %q (%x), want %q (%x)",
					tc.rawTarget, gotTarget, []byte(gotTarget), tc.rawTarget, []byte(tc.rawTarget))
			}
		})
	}
}
