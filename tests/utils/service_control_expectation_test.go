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
	"net/http"
	"testing"

	scpb "cloud.google.com/go/servicecontrol/apiv1/servicecontrolpb"
	"github.com/golang/protobuf/proto"
)

func TestVerifyReportRequestExpectations(t *testing.T) {
	marshalReport := func(t *testing.T, ops ...*scpb.Operation) *ServiceRequest {
		t.Helper()
		b, err := proto.Marshal(&scpb.ReportRequest{Operations: ops})
		if err != nil {
			t.Fatalf("proto.Marshal(ReportRequest) failed: %v", err)
		}
		return &ServiceRequest{
			ReqType:   ReportRequest,
			ReqHeader: http.Header{"Authorization": []string{"Bearer fake-token"}},
			ReqBody:   b,
		}
	}

	singleOp := &scpb.Operation{
		OperationName: "1.api.Op",
		LogEntries: []*scpb.LogEntry{{
			HttpRequest: &scpb.HttpRequest{
				RequestMethod: http.MethodGet,
				Status:        http.StatusOK,
			},
		}},
	}
	opWithConsumer := &scpb.Operation{
		OperationName: "1.api.Op",
		ConsumerId:    "api_key:k1",
		LogEntries:    singleOp.LogEntries,
	}
	byConsumerCompanion := &scpb.Operation{
		OperationName: "1.api.Op",
		ConsumerId:    "api_key:k1",
		Labels: map[string]string{
			"serviceruntime.googleapis.com/consumer_project": "project_number:123456",
		},
	}

	tests := []struct {
		name    string
		req     *ServiceRequest
		want    ServiceControlExpectation
		wantErr bool
	}{
		{
			name: "valid_empty_consumer_id",
			req:  marshalReport(t, singleOp),
			want: ServiceControlExpectation{
				OperationName:         "1.api.Op",
				ExpectEmptyConsumerID: true,
				HTTPMethod:            http.MethodGet,
				HTTPStatus:            http.StatusOK,
				AuthHeader:            "Bearer fake-token",
			},
		},
		{
			name: "valid_primary_and_by_consumer_companion",
			req:  marshalReport(t, opWithConsumer, byConsumerCompanion),
			want: ServiceControlExpectation{
				OperationName: "1.api.Op",
				ConsumerID:    "api_key:k1",
				HTTPMethod:    http.MethodGet,
				HTTPStatus:    http.StatusOK,
			},
		},
		{
			name: "empty_operation_name_rejected",
			req:  marshalReport(t, singleOp),
			want: ServiceControlExpectation{
				HTTPMethod: http.MethodGet,
				HTTPStatus: http.StatusOK,
			},
			wantErr: true,
		},
		{
			name: "non_empty_consumer_fails_expect_empty",
			req:  marshalReport(t, opWithConsumer),
			want: ServiceControlExpectation{
				OperationName:         "1.api.Op",
				ExpectEmptyConsumerID: true,
			},
			wantErr: true,
		},
		{
			name: "multiple_operations_rejected",
			req:  marshalReport(t, singleOp, opWithConsumer),
			want: ServiceControlExpectation{
				OperationName: "1.api.Op",
			},
			wantErr: true,
		},
		{
			name: "multiple_log_entries_rejected",
			req: marshalReport(t, &scpb.Operation{
				OperationName: "1.api.Op",
				LogEntries:    []*scpb.LogEntry{singleOp.LogEntries[0], singleOp.LogEntries[0]},
			}),
			want: ServiceControlExpectation{
				OperationName: "1.api.Op",
				HTTPMethod:    http.MethodGet,
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := VerifyReportRequest(tc.req, tc.want)
			if (err != nil) != tc.wantErr {
				t.Errorf("VerifyReportRequest(%+v) err = %v, wantErr = %v", tc.want, err, tc.wantErr)
			}
		})
	}
}
