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

// Package apigw_grpc_web_stream_test verifies API Gateway gRPC-Web client and
// server streaming with CORS enabled.
package apigw_grpc_web_stream_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	bsclient "github.com/GoogleCloudPlatform/esp-v2/tests/endpoints/bookstore_grpc/client"
	"github.com/GoogleCloudPlatform/esp-v2/tests/env"
	"github.com/GoogleCloudPlatform/esp-v2/tests/env/platform"
	"github.com/GoogleCloudPlatform/esp-v2/tests/utils"

	"google.golang.org/protobuf/encoding/protowire"
)

const (
	streamCORSOrigin = "http://cloud.google.com"
	streamCORSExpose = "grpc-status,grpc-message"
)

var sharedInteropCORSEnv *env.TestEnv

// TestMain runs the test suite and tears down shared test environments.
func TestMain(m *testing.M) {
	code := m.Run()
	env.TearDownAll(nil, sharedInteropCORSEnv)
	os.Exit(code)
}

// TestGRPCWebClientStreamingAutoCORS verifies client-streaming gRPC-Web calls
// with auto-CORS headers enabled.
func TestGRPCWebClientStreamingAutoCORS(t *testing.T) {
	s := setupGRPCWebStreamCORSEnv(t)
	addr := s.ListenerAddr()
	const rpcPath = "/grpc.testing.TestService/StreamingInputCall"
	// Payloads of 3, 4, and 5 bytes sum to 12 bytes total.
	frames := [][]byte{
		encodeStreamingInputCallRequestWire([]byte("abc")),
		encodeStreamingInputCallRequestWire([]byte("defg")),
		encodeStreamingInputCallRequestWire([]byte("hijkl")),
	}

	resp, err := sendGRPCWebFrames(t.Context(), addr, rpcPath, streamCORSOrigin, frames)
	if err != nil {
		t.Fatalf("sendGRPCWebFrames(%q, %q) failed: %v", addr, rpcPath, err)
	}
	if resp.status != http.StatusOK {
		t.Fatalf("sendGRPCWebFrames(%q, %q) status = %d, want %d", addr, rpcPath, resp.status, http.StatusOK)
	}
	if got := resp.headers.Get("Access-Control-Allow-Origin"); got != streamCORSOrigin {
		t.Errorf("sendGRPCWebFrames(%q, %q) Access-Control-Allow-Origin = %q, want %q", addr, rpcPath, got, streamCORSOrigin)
	}
	if got := resp.headers.Get("Access-Control-Expose-Headers"); got != streamCORSExpose {
		t.Errorf("sendGRPCWebFrames(%q, %q) Access-Control-Expose-Headers = %q, want %q", addr, rpcPath, got, streamCORSExpose)
	}
	if len(resp.dataFrames) != 1 {
		t.Errorf("sendGRPCWebFrames(%q, %q) response frame count = %d, want 1", addr, rpcPath, len(resp.dataFrames))
	} else {
		gotSize, err := decodeStreamingInputCallResponseWire(resp.dataFrames[0])
		if err != nil {
			t.Errorf("decodeStreamingInputCallResponseWire(%x) failed: %v", resp.dataFrames[0], err)
		} else if wantSize := int32(12); gotSize != wantSize {
			t.Errorf("sendGRPCWebFrames(%q, %q) aggregated_payload_size = %d, want %d", addr, rpcPath, gotSize, wantSize)
		}
	}
	if !resp.hasTrailerFrame {
		t.Errorf("sendGRPCWebFrames(%q, %q) missing gRPC-Web 0x80 trailer frame (trailer: %v)", addr, rpcPath, resp.trailer)
	}
	if got, want := resp.trailer["grpc-status"], "0"; got != want {
		t.Errorf("sendGRPCWebFrames(%q, %q) grpc-status = %q, want %q", addr, rpcPath, got, want)
	}
}

// TestGRPCWebServerStreamingAutoCORS verifies server-streaming gRPC-Web calls
// with auto-CORS headers enabled.
func TestGRPCWebServerStreamingAutoCORS(t *testing.T) {
	s := setupGRPCWebStreamCORSEnv(t)
	addr := s.ListenerAddr()
	const rpcPath = "/grpc.testing.TestService/StreamingOutputCall"
	wantSizes := []int{3, 4, 5, 6}
	frames := [][]byte{
		encodeStreamingOutputCallRequestWire(wantSizes),
	}

	resp, err := sendGRPCWebFrames(t.Context(), addr, rpcPath, streamCORSOrigin, frames)
	if err != nil {
		t.Fatalf("sendGRPCWebFrames(%q, %q) failed: %v", addr, rpcPath, err)
	}
	if resp.status != http.StatusOK {
		t.Fatalf("sendGRPCWebFrames(%q, %q) status = %d, want %d", addr, rpcPath, resp.status, http.StatusOK)
	}
	if got := resp.headers.Get("Access-Control-Allow-Origin"); got != streamCORSOrigin {
		t.Errorf("sendGRPCWebFrames(%q, %q) Access-Control-Allow-Origin = %q, want %q", addr, rpcPath, got, streamCORSOrigin)
	}
	if got := resp.headers.Get("Access-Control-Expose-Headers"); got != streamCORSExpose {
		t.Errorf("sendGRPCWebFrames(%q, %q) Access-Control-Expose-Headers = %q, want %q", addr, rpcPath, got, streamCORSExpose)
	}
	if len(resp.dataFrames) != len(wantSizes) {
		t.Errorf("sendGRPCWebFrames(%q, %q) message count = %d, want %d", addr, rpcPath, len(resp.dataFrames), len(wantSizes))
	} else {
		for i, wantSize := range wantSizes {
			gotBody, err := decodeStreamingOutputCallResponseWire(resp.dataFrames[i])
			if err != nil {
				t.Errorf("frame[%d] decodeStreamingOutputCallResponseWire(%x) failed: %v", i, resp.dataFrames[i], err)
				continue
			}
			wantBody := make([]byte, wantSize)
			if !bytes.Equal(gotBody, wantBody) {
				t.Errorf("frame[%d] payload body = %x (len %d), want %d zero bytes", i, gotBody, len(gotBody), wantSize)
			}
		}
	}
	if !resp.hasTrailerFrame {
		t.Errorf("sendGRPCWebFrames(%q, %q) missing gRPC-Web 0x80 trailer frame (trailer: %v)", addr, rpcPath, resp.trailer)
	}
	if got, want := resp.trailer["grpc-status"], "0"; got != want {
		t.Errorf("sendGRPCWebFrames(%q, %q) grpc-status = %q, want %q", addr, rpcPath, got, want)
	}
}

func setupGRPCWebStreamCORSEnv(t *testing.T) *env.TestEnv {
	t.Helper()
	if sharedInteropCORSEnv != nil {
		return sharedInteropCORSEnv
	}

	s := env.NewTestEnv(platform.TestAPIGWGRPCWebStream, platform.GrpcInteropSidecar)
	s.ServiceControlServer.SetDiscardRequests(true)
	args := append([]string{
		"--cors_preset=basic",
		"--cors_allow_origin=" + streamCORSOrigin,
		"--cors_allow_methods=GET, POST, OPTIONS",
		"--cors_allow_headers=content-type,x-grpc-web,x-user-agent",
		"--cors_expose_headers=" + streamCORSExpose,
	}, utils.CommonArgs()...)

	if err := s.Setup(args); err != nil {
		s.TearDown(t)
		t.Fatalf("s.Setup(%v) for GrpcInteropSidecar CORS env failed: %v", args, err)
	}
	sharedInteropCORSEnv = s
	return sharedInteropCORSEnv
}

// encodeStreamingInputCallRequestWire encodes
// grpc.testing.StreamingInputCallRequest{payload: Payload{body: body}}.
// StreamingInputCallRequest field 1 (payload, bytes) -> Payload field 2
// (body, bytes).
func encodeStreamingInputCallRequestWire(body []byte) []byte {
	var payload []byte
	payload = protowire.AppendTag(payload, 2, protowire.BytesType)
	payload = protowire.AppendBytes(payload, body)

	var req []byte
	req = protowire.AppendTag(req, 1, protowire.BytesType)
	req = protowire.AppendBytes(req, payload)
	return req
}

// encodeStreamingOutputCallRequestWire encodes a
// grpc.testing.StreamingOutputCallRequest with response_parameters sizes.
// StreamingOutputCallRequest field 2 (response_parameters, bytes) ->
// ResponseParameters field 1 (size, varint).
func encodeStreamingOutputCallRequestWire(sizes []int) []byte {
	var out []byte
	for _, size := range sizes {
		var param []byte
		param = protowire.AppendTag(param, 1, protowire.VarintType)
		param = protowire.AppendVarint(param, uint64(size))

		out = protowire.AppendTag(out, 2, protowire.BytesType)
		out = protowire.AppendBytes(out, param)
	}
	return out
}

// decodeStreamingInputCallResponseWire decodes field 1
// (aggregated_payload_size, varint) from a grpc.testing.StreamingInputCallResponse.
func decodeStreamingInputCallResponseWire(b []byte) (int32, error) {
	var gotSize int32
	var found bool
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return 0, protowire.ParseError(n)
		}
		b = b[n:]
		if num == 1 && typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return 0, protowire.ParseError(m)
			}
			gotSize = int32(v)
			found = true
			b = b[m:]
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return 0, protowire.ParseError(m)
		}
		b = b[m:]
	}
	if !found {
		return 0, errors.New("missing aggregated_payload_size field")
	}
	return gotSize, nil
}

// decodeStreamingOutputCallResponseWire decodes Payload.body (field 1 ->
// field 2, bytes) from a grpc.testing.StreamingOutputCallResponse.
func decodeStreamingOutputCallResponseWire(b []byte) ([]byte, error) {
	var payloadBytes []byte
	var hasPayload bool
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return nil, protowire.ParseError(n)
		}
		b = b[n:]
		if num == 1 && typ == protowire.BytesType {
			v, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return nil, protowire.ParseError(m)
			}
			payloadBytes = v
			hasPayload = true
			b = b[m:]
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return nil, protowire.ParseError(m)
		}
		b = b[m:]
	}
	if !hasPayload {
		return nil, errors.New("missing payload field")
	}

	var body []byte
	for len(payloadBytes) > 0 {
		num, typ, n := protowire.ConsumeTag(payloadBytes)
		if n < 0 {
			return nil, protowire.ParseError(n)
		}
		payloadBytes = payloadBytes[n:]
		if num == 2 && typ == protowire.BytesType {
			v, m := protowire.ConsumeBytes(payloadBytes)
			if m < 0 {
				return nil, protowire.ParseError(m)
			}
			body = v
			payloadBytes = payloadBytes[m:]
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, payloadBytes)
		if m < 0 {
			return nil, protowire.ParseError(m)
		}
		payloadBytes = payloadBytes[m:]
	}
	return body, nil
}

type grpcWebStreamResponse struct {
	headers         http.Header
	status          int
	dataFrames      [][]byte
	trailer         bsclient.GRPCWebTrailer
	hasTrailerFrame bool
}

func sendGRPCWebFrames(ctx context.Context, addr, rpcPath, origin string, frames [][]byte) (grpcWebStreamResponse, error) {
	var rawBuf bytes.Buffer
	for _, msgBytes := range frames {
		var header [5]byte
		binary.BigEndian.PutUint32(header[1:], uint32(len(msgBytes)))
		rawBuf.Write(header[:])
		rawBuf.Write(msgBytes)
	}
	encoded := make([]byte, base64.StdEncoding.EncodedLen(rawBuf.Len()))
	base64.StdEncoding.Encode(encoded, rawBuf.Bytes())

	reqURL := fmt.Sprintf("http://%s%s", addr, rpcPath)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, bytes.NewReader(encoded))
	if err != nil {
		return grpcWebStreamResponse{}, fmt.Errorf("creating gRPC-Web request for %q: %v", reqURL, err)
	}
	req.Header.Set("X-User-Agent", "grpc-web-javascript/0.1")
	req.Header.Set("Content-Type", "application/grpc-web-text")
	req.Header.Set("Accept", "application/grpc-web-text")
	req.Header.Set("X-Grpc-Web", "1")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}

	httpClient := &http.Client{Timeout: 30 * time.Second}
	resp, err := httpClient.Do(req)
	if err != nil {
		return grpcWebStreamResponse{}, fmt.Errorf("sending gRPC-Web request to %q: %v", reqURL, err)
	}
	defer resp.Body.Close()

	out := grpcWebStreamResponse{
		headers: resp.Header,
		status:  resp.StatusCode,
		trailer: make(bsclient.GRPCWebTrailer),
	}

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return out, fmt.Errorf("reading gRPC-Web response body from %q: %v", reqURL, err)
	}
	if resp.StatusCode != http.StatusOK {
		return out, nil
	}

	decoded := make([]byte, base64.StdEncoding.DecodedLen(len(respBytes)))
	nRead, nWritten := 0, 0
	for nRead < len(respBytes) {
		n, err := base64.StdEncoding.Decode(decoded[nWritten:], respBytes[nRead:])
		nWritten += n
		if err == nil {
			break
		}
		var corruptErr base64.CorruptInputError
		if !errors.As(err, &corruptErr) || n == 0 || int(corruptErr) <= 0 || int(corruptErr) > len(respBytes)-nRead {
			return out, fmt.Errorf("decoding gRPC-Web base64 response at offset %d: %v", nRead, err)
		}
		// application/grpc-web-text concatenates padded base64 chunks; Go's
		// base64.Decode reports CorruptInputError at the start of the next
		// chunk immediately following a '=' padding boundary.
		chunk := bytes.TrimRight(respBytes[nRead:nRead+int(corruptErr)], "\r\n")
		if len(chunk) == 0 || chunk[len(chunk)-1] != '=' {
			return out, fmt.Errorf("decoding gRPC-Web base64 response at offset %d: %v", nRead+int(corruptErr), err)
		}
		nRead += int(corruptErr)
	}

	reader := bytes.NewReader(decoded[:nWritten])
	for {
		var header [5]byte
		if _, err := io.ReadFull(reader, header[:]); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return out, fmt.Errorf("reading gRPC-Web frame header: %v", err)
		}
		isTrailer := (header[0] & 0x80) != 0
		length := binary.BigEndian.Uint32(header[1:])
		payload := make([]byte, length)
		if _, err := io.ReadFull(reader, payload); err != nil {
			return out, fmt.Errorf("reading gRPC-Web frame payload (%d bytes): %v", length, err)
		}
		if isTrailer {
			out.hasTrailerFrame = true
			for _, line := range strings.Split(string(payload), "\r\n") {
				key, val, ok := strings.Cut(strings.TrimSpace(line), ":")
				if ok {
					out.trailer[strings.TrimSpace(key)] = strings.TrimSpace(val)
				}
			}
			break
		}
		out.dataFrames = append(out.dataFrames, payload)
	}

	// Trailers-only responses carry grpc-status/grpc-message in HTTP headers
	// rather than a 0x80 body frame.
	if !out.hasTrailerFrame {
		if grpcStatus := resp.Header.Get("grpc-status"); grpcStatus != "" {
			out.trailer["grpc-status"] = grpcStatus
		}
		if grpcMsg := resp.Header.Get("grpc-message"); grpcMsg != "" {
			out.trailer["grpc-message"] = grpcMsg
		}
	}
	return out, nil
}
