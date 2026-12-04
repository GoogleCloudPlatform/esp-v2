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

package utils

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/ioutil"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// rpcStatus is a type, used to parse the json format of google.rpc.Status,
// https://github.com/googleapis/googleapis/blob/master/google/rpc/status.proto.
type rpcStatus struct {
	Code    uint16
	Message string
}

func (r rpcStatus) toString() string {
	return fmt.Sprintf("{\"code\":%v,\"message\":\"%s\"}", r.Code, r.Message)
}

// RpcStatusDeterministicJsonFormat converts the unordered json format of
// rpcStatus to an ordered one.
func RpcStatusDeterministicJsonFormat(jsonBytes []byte) string {
	var jsonErr rpcStatus
	_ = json.Unmarshal(jsonBytes, &jsonErr)
	return jsonErr.toString()
}

// DoWithHeaders performs a GET/POST/PUT/DELETE/PATCH request to a specified url
// with given headers and message(if provided).
func DoWithHeaders(url, method, message string, headers map[string]string) (http.Header, []byte, error) {
	return DoWithHeadersAndTimeout(url, method, message, headers, 0)
}

// DoWithHeadersAndTimeout performs a GET/POST/PUT/DELETE/PATCH request to a
// specified url with given headers and message(if provided).
// If a non-0 timeout is provided, the client will cancel the request when the
// time limit is reached.
func DoWithHeadersAndTimeout(url, method, message string, headers map[string]string, timeout time.Duration) (http.Header, []byte, error) {
	var request *http.Request
	var err error
	if method == "DELETE" || method == "GET" {
		request, err = http.NewRequest(method, url, nil)
	} else {
		msg := map[string]string{
			"message": message,
		}
		var buf bytes.Buffer
		if err := json.NewEncoder(&buf).Encode(msg); err != nil {
			return nil, nil, err
		}
		request, err = http.NewRequest(method, url, &buf)
	}

	if err != nil {
		return nil, nil, fmt.Errorf("create request error: %v", err)
	}

	if message != "" {
		request.Header.Set("Content-Type", "application/json")
	}

	for k, v := range headers {
		request.Header.Set(k, v)
	}

	client := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Timeout: timeout,
	}

	resp, err := client.Do(request)
	if err != nil {
		return nil, nil, fmt.Errorf("http %s error: %v", method, err)
	}
	defer resp.Body.Close()

	bodyBytes, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("http got error: %v", err)
	}

	if resp.StatusCode != http.StatusOK {
		if resp.Header.Get("Content-Type") == "application/json" {
			return resp.Header, bodyBytes, fmt.Errorf("http response status is not 200 OK: %s, %s", resp.Status, RpcStatusDeterministicJsonFormat(bodyBytes))
		}
		return resp.Header, bodyBytes, fmt.Errorf("http response status is not 200 OK: %s, %s", resp.Status, bodyBytes)
	}
	return resp.Header, bodyBytes, err
}

type HeaderValueChecker func(gotHeaderVal string) bool

// CheckHeaderExist will check for the given header name in the headers.
// If a value is provided, it will check the value is contained in the original header value.
func CheckHeaderExist(headers http.Header, wantHeaderName string, valueChecker HeaderValueChecker) bool {
	for headerName, headerVals := range headers {
		if headerName == wantHeaderName {
			if valueChecker(strings.Join(headerVals, ";")) {
				return true
			}
		}
	}
	return false
}

// DoHTTP sends an HTTP request with a raw body and returns headers, status
// code, and body without failing on non-200 status codes. Redirects are
// followed using a default http.Client.
func DoHTTP(ctx context.Context, targetURL, method, body string, headers map[string]string) (http.Header, int, string, error) {
	return doHTTPWithClient(ctx, &http.Client{}, targetURL, method, body, headers)
}

// DoHTTPNoRedirect sends an HTTP request like DoHTTP, but returns redirect
// responses (3xx) directly without following them.
func DoHTTPNoRedirect(ctx context.Context, targetURL, method, body string, headers map[string]string) (http.Header, int, string, error) {
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return doHTTPWithClient(ctx, client, targetURL, method, body, headers)
}

func doHTTPWithClient(ctx context.Context, client *http.Client, targetURL, method, body string, headers map[string]string) (http.Header, int, string, error) {
	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
	if err != nil {
		return nil, 0, "", err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, "", err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, 0, "", err
	}
	return resp.Header, resp.StatusCode, string(respBody), nil
}

// DoRawPathHTTP sends an HTTP request to hostPort using rawPathAndQuery
// verbatim without client-side path cleaning, percent re-encoding, or redirect
// following.
func DoRawPathHTTP(ctx context.Context, hostPort, method, rawPathAndQuery, body string, headers map[string]string) (http.Header, int, string, error) {
	if hasNonASCII(rawPathAndQuery) {
		return doRawPathHTTPWire(ctx, hostPort, method, rawPathAndQuery, body, headers)
	}
	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+hostPort, bodyReader)
	if err != nil {
		return nil, 0, "", err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if strings.HasPrefix(rawPathAndQuery, "//") {
		rawPath, rawQuery, hasQuery := strings.Cut(rawPathAndQuery, "?")
		if unescaped, err := url.PathUnescape(rawPath); err == nil {
			req.URL.Path = unescaped
			req.URL.RawPath = rawPath
			req.URL.RawQuery = rawQuery
			req.URL.ForceQuery = hasQuery && rawQuery == ""
		}
	} else {
		req.URL.Opaque = rawPathAndQuery
	}
	// Fall back to writing the raw HTTP/1.1 request line over TCP whenever
	// net/url cannot preserve rawPathAndQuery verbatim (for example,
	// "//"-prefixed paths with malformed percent-encoding such as %ZZ).
	if req.URL.RequestURI() != rawPathAndQuery {
		return doRawPathHTTPWire(ctx, hostPort, method, rawPathAndQuery, body, headers)
	}
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, "", err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, 0, "", err
	}
	return resp.Header, resp.StatusCode, string(respBody), nil
}

func hasNonASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return true
		}
	}
	return false
}

func doRawPathHTTPWire(ctx context.Context, hostPort, method, rawPathAndQuery, body string, headers map[string]string) (http.Header, int, string, error) {
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", hostPort)
	if err != nil {
		return nil, 0, "", err
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return nil, 0, "", err
		}
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s %s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n", method, rawPathAndQuery, hostPort)
	hasContentLength := false
	for k, v := range headers {
		if strings.EqualFold(k, "Host") || strings.EqualFold(k, "Connection") {
			continue
		}
		if strings.EqualFold(k, "Content-Length") {
			hasContentLength = true
		}
		fmt.Fprintf(&sb, "%s: %s\r\n", k, v)
	}
	if body != "" && !hasContentLength {
		fmt.Fprintf(&sb, "Content-Length: %d\r\n", len(body))
	}
	sb.WriteString("\r\n")
	sb.WriteString(body)
	if _, err := io.WriteString(conn, sb.String()); err != nil {
		return nil, 0, "", err
	}
	dummyReq, err := http.NewRequest(method, "http://"+hostPort, nil)
	if err != nil {
		return nil, 0, "", err
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), dummyReq)
	if err != nil {
		return nil, 0, "", err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, 0, "", err
	}
	return resp.Header, resp.StatusCode, string(respBody), nil
}

// DoCORSPreflight sends an HTTP OPTIONS preflight request with CORS headers
// and returns headers, status code, and body without following redirects.
func DoCORSPreflight(ctx context.Context, targetURL, origin, requestMethod, requestHeaders string) (http.Header, int, string, error) {
	headers := map[string]string{
		"Origin":                        origin,
		"Access-Control-Request-Method": requestMethod,
	}
	if requestHeaders != "" {
		headers["Access-Control-Request-Headers"] = requestHeaders
	}
	return DoHTTPNoRedirect(ctx, targetURL, http.MethodOptions, "", headers)
}

// SendRawTCP writes rawRequest over a raw TCP connection to addr with timeout
// and returns the full response read until EOF.
func SendRawTCP(ctx context.Context, addr, rawRequest string, timeout time.Duration) (string, error) {
	dialer := &net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return "", err
	}
	if _, err := conn.Write([]byte(rawRequest)); err != nil {
		return "", err
	}
	resp, err := io.ReadAll(conn)
	if err != nil {
		return "", err
	}
	return string(resp), nil
}

// SendRawTCPStatusLine writes rawRequest over a raw TCP connection to addr
// with timeout and returns only the first HTTP status line.
func SendRawTCPStatusLine(ctx context.Context, addr, rawRequest string, timeout time.Duration) (string, error) {
	dialer := &net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return "", err
	}
	if _, err := conn.Write([]byte(rawRequest)); err != nil {
		return "", err
	}
	return bufio.NewReader(conn).ReadString('\n')
}
