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
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/golang/protobuf/proto"

	scpb "cloud.google.com/go/servicecontrol/apiv1/servicecontrolpb"
	structpb "github.com/golang/protobuf/ptypes/struct"
	ltypepb "google.golang.org/genproto/googleapis/logging/type"
)

type ServiceRequestType int

const (
	CheckRequest = 1 + iota
	QuotaRequest
	ReportRequest
)

type ServiceRequest struct {
	ReqType   ServiceRequestType
	ReqHeader http.Header
	ReqBody   []byte
}

type ExpectedCheck struct {
	Version                string
	ServiceName            string
	ServiceConfigID        string
	ConsumerID             string
	OperationName          string
	CallerIp               string
	AndroidCertFingerprint string
	AndroidPackageName     string
	ApiKey                 string
	IosBundleID            string
	Referer                string
}

type ExpectedQuota struct {
	ConsumerID      string
	MethodName      string
	QuotaMetrics    map[string]int64
	QuotaMode       scpb.QuotaOperation_QuotaMode
	ServiceConfigID string
	ServiceName     string
}

type ExpectedReport struct {
	Aggregate                    int64
	Version                      string
	ServiceName                  string
	ServiceConfigID              string
	ApiVersion                   string
	ApiMethod                    string
	ApiName                      string
	ApiKeyInOperationAndLogEntry string
	ApiKeyInLogEntryOnly         string
	ApiKeyState                  string
	ProducerProjectID            string
	ConsumerProjectID            string
	URL                          string
	Location                     string
	HttpMethod                   string
	LogMessage                   string
	ResponseCode                 int
	HttpStatusCode               int
	GrpcStatusCode               string
	Referer                      string
	StatusCode                   string
	ErrorCause                   string
	FrontendProtocol             string
	BackendProtocol              string
	Platform                     string
	JwtAuthCredentialId          string
	RequestHeaders               string
	ResponseHeaders              string
	ResponseCodeDetail           string
	JwtPayloads                  string
	Trace                        string
}

type distOptions struct {
	Buckets int32
	Growth  float64
	Scale   float64
}

type MetricCreator int

const (
	MTProducer MetricCreator = 1 + iota
	MTConsumer
	MTProducerByConsumer
	MTProducerUnderGrpcStream
	MTConsumerUnderGrpcStream
)

type MetricValueType int

const (
	Int64 MetricValueType = 1 + iota
	Distribution
)

type MetricValueInfo struct {
	MetricCreator   MetricCreator
	MetricValueType MetricValueType
	// Whether to use this metric when creating a ExpectedReport
	ShouldInit bool
}

var (
	timeDistOptions = distOptions{29, 2.0, 1e-6}
	sizeDistOptions = distOptions{8, 10.0, 1}
	randomMetrics   = map[string]MetricValueInfo{
		"serviceruntime.googleapis.com/api/consumer/total_latencies": {
			MetricCreator:   MTConsumer,
			MetricValueType: Distribution,
			ShouldInit:      true,
		},
		"serviceruntime.googleapis.com/api/producer/total_latencies": {
			MetricCreator:   MTProducer,
			MetricValueType: Distribution,
			ShouldInit:      true,
		},
		"serviceruntime.googleapis.com/api/producer/by_consumer/total_latencies": {
			MetricCreator:   MTProducerByConsumer,
			MetricValueType: Distribution,
			ShouldInit:      true,
		},
		"serviceruntime.googleapis.com/api/producer/backend_latencies": {
			MetricCreator:   MTProducer,
			MetricValueType: Distribution,
			ShouldInit:      true,
		},
		"serviceruntime.googleapis.com/api/producer/by_consumer/backend_latencies": {
			MetricCreator:   MTProducerByConsumer,
			MetricValueType: Distribution,
			ShouldInit:      true,
		},
		"serviceruntime.googleapis.com/api/producer/request_overhead_latencies": {
			MetricCreator:   MTProducer,
			MetricValueType: Distribution,
			ShouldInit:      true,
		},
		"serviceruntime.googleapis.com/api/producer/by_consumer/request_overhead_latencies": {
			MetricCreator:   MTProducerByConsumer,
			MetricValueType: Distribution,
			ShouldInit:      true,
		},
		"serviceruntime.googleapis.com/api/consumer/request_sizes": {
			MetricCreator:   MTConsumer,
			MetricValueType: Distribution,
		},
		"serviceruntime.googleapis.com/api/consumer/response_sizes": {
			MetricCreator:   MTConsumer,
			MetricValueType: Distribution,
		},
		"serviceruntime.googleapis.com/api/producer/request_sizes": {
			MetricCreator:   MTProducer,
			MetricValueType: Distribution,
		},
		"serviceruntime.googleapis.com/api/producer/response_sizes": {
			MetricCreator:   MTProducer,
			MetricValueType: Distribution,
		},
		"serviceruntime.googleapis.com/api/producer/by_consumer/request_sizes": {
			MetricCreator:   MTProducerByConsumer,
			MetricValueType: Distribution,
		},
		"serviceruntime.googleapis.com/api/producer/by_consumer/response_sizes": {
			MetricCreator:   MTProducerByConsumer,
			MetricValueType: Distribution,
		},
	}
	randomLogEntries = []string{
		"timestamp",
	}
	fakeDistVal  = 1000
	fakeInt64Val = 200
)

func CreateCheck(er *ExpectedCheck) scpb.CheckRequest {
	erPb := scpb.CheckRequest{
		ServiceName:     er.ServiceName,
		ServiceConfigId: er.ServiceConfigID,
		Operation: &scpb.Operation{
			OperationName: er.OperationName,
			ConsumerId:    er.ConsumerID,
			Labels: map[string]string{
				"servicecontrol.googleapis.com/user_agent":    "ESPv2",
				"servicecontrol.googleapis.com/service_agent": "ESPv2/" + er.Version,
			},
		},
	}
	if er.CallerIp != "" {
		erPb.Operation.Labels["servicecontrol.googleapis.com/caller_ip"] =
			er.CallerIp
	}

	if er.AndroidCertFingerprint != "" {
		erPb.Operation.Labels["servicecontrol.googleapis.com/android_cert_fingerprint"] = er.AndroidCertFingerprint
	}

	if er.AndroidPackageName != "" {
		erPb.Operation.Labels["servicecontrol.googleapis.com/android_package_name"] = er.AndroidPackageName
	}

	if er.IosBundleID != "" {
		erPb.Operation.Labels["servicecontrol.googleapis.com/ios_bundle_id"] = er.IosBundleID
	}

	if er.Referer != "" {
		erPb.Operation.Labels["servicecontrol.googleapis.com/referer"] = er.Referer
	}

	return erPb
}

func responseCodes(code int) (response, class string) {
	return fmt.Sprintf("%d", code),
		fmt.Sprintf("%dxx", code/100)
}

func createReportLabels(er *ExpectedReport) map[string]string {
	response, class := responseCodes(er.ResponseCode)
	labels := map[string]string{
		"servicecontrol.googleapis.com/service_agent": "ESPv2/" + er.Version,
		"servicecontrol.googleapis.com/user_agent":    "ESPv2",
		"serviceruntime.googleapis.com/api_method":    er.ApiMethod,
		"/response_code":       response,
		"/response_code_class": class,
	}
	if er.StatusCode != "" {
		labels["/status_code"] = er.StatusCode
	}

	if er.Location != "" {
		labels["cloud.googleapis.com/location"] = er.Location
	}

	if er.FrontendProtocol != "" {
		labels["/protocol"] = er.FrontendProtocol
	} else {
		labels["/protocol"] = "unknown"
	}
	if er.BackendProtocol != "" {
		labels["servicecontrol.googleapis.com/backend_protocol"] = er.BackendProtocol
	}

	if er.ApiVersion != "" {
		labels["serviceruntime.googleapis.com/api_version"] = er.ApiVersion
	}

	if er.Platform != "" {
		labels["servicecontrol.googleapis.com/platform"] = er.Platform
	} else {
		labels["servicecontrol.googleapis.com/platform"] = "unknown"
	}

	if er.ApiKeyInOperationAndLogEntry != "" {
		labels["/credential_id"] = "apikey:" + er.ApiKeyInOperationAndLogEntry
	}
	if er.JwtAuthCredentialId != "" {
		labels["/credential_id"] = "jwtauth:" + er.JwtAuthCredentialId
	}

	return labels
}

func makeStringValue(v string) *structpb.Value {
	return &structpb.Value{Kind: &structpb.Value_StringValue{v}}
}

func makeNumberValue(v int) *structpb.Value {
	return &structpb.Value{Kind: &structpb.Value_NumberValue{float64(v)}}
}

// For responseCodeDetail in form of FOO{BAR}, this method only keeps FOO.
func sanitizeResponseCodeDetail(raw string) string {
	if idx := strings.Index(raw, "{"); idx != -1 {
		return raw[:idx]
	}
	return raw
}
func createLogEntry(er *ExpectedReport) *scpb.LogEntry {
	httpRequest := &scpb.HttpRequest{}
	httpRequest.Status = int32(er.ResponseCode)
	httpRequest.RemoteIp = "127.0.0.1"
	if er.URL != "" {
		httpRequest.RequestUrl = er.URL
	}
	if er.Referer != "" {
		httpRequest.Referer = er.Referer
	}
	if er.HttpMethod != "" {
		httpRequest.RequestMethod = er.HttpMethod
	}
	if er.FrontendProtocol != "" {
		httpRequest.Protocol = er.FrontendProtocol
	}

	pl := make(map[string]*structpb.Value)
	pl["api_method"] = makeStringValue(er.ApiMethod)
	pl["api_key_state"] = makeStringValue(er.ApiKeyState)
	if er.ResponseCodeDetail != "" {
		pl["response_code_detail"] = makeStringValue(sanitizeResponseCodeDetail(er.ResponseCodeDetail))

	} else {
		pl["response_code_detail"] = makeStringValue("via_upstream")
	}

	if er.ApiVersion != "" {
		pl["api_version"] = makeStringValue(er.ApiVersion)
	}
	if er.ProducerProjectID != "" {
		pl["producer_project_id"] = makeStringValue(er.ProducerProjectID)
	}

	if er.ApiKeyInOperationAndLogEntry != "" {
		pl["api_key"] = makeStringValue(er.ApiKeyInOperationAndLogEntry)
	}
	if er.ApiKeyInLogEntryOnly != "" {
		pl["api_key"] = makeStringValue(er.ApiKeyInLogEntryOnly)
	}

	if er.ApiName != "" {
		pl["api_name"] = makeStringValue(er.ApiName)
	}
	if er.Location != "" {
		pl["location"] = makeStringValue(er.Location)
	}
	if er.LogMessage != "" {
		pl["log_message"] = makeStringValue(er.LogMessage)
	}
	if er.ErrorCause != "" {
		pl["error_cause"] = makeStringValue(er.ErrorCause)
	}
	if er.RequestHeaders != "" {
		pl["request_headers"] = makeStringValue(er.RequestHeaders)
	}
	if er.ResponseHeaders != "" {
		pl["response_headers"] = makeStringValue(er.ResponseHeaders)
	}
	if er.JwtPayloads != "" {
		pl["jwt_payloads"] = makeStringValue(er.JwtPayloads)
	}
	if er.Version != "" {
		pl["service_agent"] = makeStringValue(fmt.Sprintf("ESPv2/%s", er.Version))
	}
	if er.ErrorCause != "" {
		pl["error_cause"] = makeStringValue(er.ErrorCause)
	}
	pl["service_config_id"] = makeStringValue("test-config-id")

	severity := ltypepb.LogSeverity_INFO
	if er.ResponseCode >= 400 {
		severity = ltypepb.LogSeverity_ERROR
	}

	// HTTP status code is always populated. gRPC status code is only for gRPC
	// requests.
	if er.GrpcStatusCode != "" {
		pl["grpc_status_code"] = makeStringValue(er.GrpcStatusCode)
	} else {
		// They should match by default.
		er.HttpStatusCode = er.ResponseCode
	}
	pl["http_status_code"] = makeNumberValue(er.HttpStatusCode)

	entry := &scpb.LogEntry{
		Name:     "endpoints_log",
		Severity: severity,
		Payload: &scpb.LogEntry_StructPayload{
			StructPayload: &structpb.Struct{
				Fields: pl,
			},
		},
		HttpRequest: httpRequest,
	}

	if er.Trace != "" {
		entry.Trace = er.Trace
	}

	return entry
}

func createInt64MetricSet(name string, value int64) *scpb.MetricValueSet {
	return &scpb.MetricValueSet{
		MetricName: name,
		MetricValues: []*scpb.MetricValue{
			&scpb.MetricValue{
				Value: &scpb.MetricValue_Int64Value{value},
			},
		},
	}
}

func createDistMetricSet(options *distOptions, name string, value int64) *scpb.MetricValueSet {
	buckets := make([]int64, options.Buckets+2)
	fValue := float64(value)
	idx := 0
	if fValue >= options.Scale {
		idx = 1 + int(math.Log(fValue/options.Scale)/math.Log(options.Growth))
		if idx >= len(buckets) {
			idx = len(buckets) - 1
		}
	}
	buckets[idx] = 1
	distValue := scpb.Distribution{
		Count:        1,
		BucketCounts: buckets,
		BucketOption: &scpb.Distribution_ExponentialBuckets_{
			&scpb.Distribution_ExponentialBuckets{
				NumFiniteBuckets: options.Buckets,
				GrowthFactor:     options.Growth,
				Scale:            options.Scale,
			},
		},
	}

	if value != 0 {
		distValue.Mean = fValue
		distValue.Minimum = fValue
		distValue.Maximum = fValue
	}
	return &scpb.MetricValueSet{
		MetricName: name,
		MetricValues: []*scpb.MetricValue{
			&scpb.MetricValue{
				Value: &scpb.MetricValue_DistributionValue{&distValue},
			},
		},
	}
}

// Update the metric with the value and aggregate it n times.
func updateDistMetricSet(m *scpb.MetricValueSet, fValue float64, n int64) {
	for _, v := range m.MetricValues {
		d := v.GetDistributionValue()
		o := d.GetExponentialBuckets()

		d.Mean = fValue
		d.Minimum = fValue
		d.Maximum = fValue
		d.Count = n
		d.SumOfSquaredDeviation = 0

		buckets := d.BucketCounts
		idx := 0
		if fValue >= o.Scale {
			idx = 1 + int(math.Log(fValue/o.Scale)/math.Log(o.GrowthFactor))
			if idx >= len(buckets) {
				idx = len(buckets) - 1
			}
		}
		for i, _ := range buckets {
			buckets[i] = 0
		}
		buckets[idx] = n
	}
}

type metricSetSorter []*scpb.MetricValueSet

func (a metricSetSorter) Len() int           { return len(a) }
func (a metricSetSorter) Swap(i, j int)      { a[i], a[j] = a[j], a[i] }
func (a metricSetSorter) Less(i, j int) bool { return a[i].MetricName < a[j].MetricName }

func createOperation(er *ExpectedReport) *scpb.Operation {
	op := &scpb.Operation{
		OperationName: er.ApiMethod,
	}

	if er.ApiKeyInOperationAndLogEntry != "" {
		op.ConsumerId = "api_key:" + er.ApiKeyInOperationAndLogEntry
	}
	op.Labels = createReportLabels(er)
	return op
}

func createByConsumerOperation(er *ExpectedReport) *scpb.Operation {
	op := createOperation(er)

	// label serviceruntime.googleapis.com/consumer_project is only for by_consumer
	if er.ConsumerProjectID != "" {
		op.Labels["serviceruntime.googleapis.com/consumer_project"] = er.ConsumerProjectID
	}

	ms := []*scpb.MetricValueSet{
		createInt64MetricSet("serviceruntime.googleapis.com/api/producer/by_consumer/request_count", 1),
		createDistMetricSet(&sizeDistOptions,
			"serviceruntime.googleapis.com/api/producer/by_consumer/request_sizes", int64(fakeDistVal)),
		createDistMetricSet(&sizeDistOptions,
			"serviceruntime.googleapis.com/api/producer/by_consumer/response_sizes", int64(fakeDistVal)),
	}

	for name, t := range randomMetrics {
		if t.ShouldInit && t.MetricCreator == MTProducerByConsumer {
			ms = append(ms, createDistMetricSet(&timeDistOptions, name, int64(fakeDistVal)))
		}
	}

	sort.Sort(metricSetSorter(ms))
	op.MetricValueSets = ms
	return op
}

// CreateReport makes a service_controller.proto ReportRequest out of an ExpectedReport
func CreateReport(er *ExpectedReport) scpb.ReportRequest {
	sendConsumer := er.ApiKeyInOperationAndLogEntry != ""
	sendByConsumer := er.ConsumerProjectID != ""

	op := createOperation(er)

	op.LogEntries = []*scpb.LogEntry{
		createLogEntry(er),
	}

	ms := []*scpb.MetricValueSet{
		createInt64MetricSet("serviceruntime.googleapis.com/api/producer/request_count", 1),
		createDistMetricSet(&sizeDistOptions,
			"serviceruntime.googleapis.com/api/producer/request_sizes", int64(fakeDistVal)),
		createDistMetricSet(&sizeDistOptions,
			"serviceruntime.googleapis.com/api/producer/response_sizes", int64(fakeDistVal)),
	}

	if sendConsumer {
		ms = append(ms,
			createInt64MetricSet("serviceruntime.googleapis.com/api/consumer/request_count", 1))
		ms = append(ms,
			createDistMetricSet(&sizeDistOptions,
				"serviceruntime.googleapis.com/api/consumer/request_sizes", int64(fakeDistVal)))
		ms = append(ms,
			createDistMetricSet(&sizeDistOptions,
				"serviceruntime.googleapis.com/api/consumer/response_sizes", int64(fakeDistVal)))
	}

	for name, t := range randomMetrics {
		if !t.ShouldInit {
			continue
		}

		if t.MetricCreator == MTProducer || sendConsumer && t.MetricCreator == MTConsumer {
			ms = append(ms, createDistMetricSet(&timeDistOptions, name, int64(fakeDistVal)))
		}
		if t.MetricCreator == MTProducerUnderGrpcStream || sendConsumer && t.MetricCreator == MTConsumerUnderGrpcStream {
			ms = append(ms, createDistMetricSet(&timeDistOptions, name, int64(fakeDistVal)))
		}
	}

	sort.Sort(metricSetSorter(ms))
	op.MetricValueSets = ms

	erPb := scpb.ReportRequest{
		ServiceName:     er.ServiceName,
		ServiceConfigId: er.ServiceConfigID,
		Operations:      []*scpb.Operation{op},
	}
	if sendByConsumer {
		erPb.Operations = append(erPb.Operations, createByConsumerOperation(er))
	}
	return erPb
}

// Override the random metrics with a fixed value and aggregate it n times.
// Remove the random fields in LogEntry
func stripRandomFields(op *scpb.Operation, n int64) error {
	// Clear some fields
	op.OperationId = ""
	op.StartTime = nil
	op.EndTime = nil

	for i, m := range op.MetricValueSets {

		if info, found := randomMetrics[m.MetricName]; found {
			switch info.MetricValueType {
			case Int64:
				op.MetricValueSets[i] = createInt64MetricSet(m.MetricName, int64(fakeInt64Val)*n)
			case Distribution:
				updateDistMetricSet(m, float64(fakeDistVal), n)
			}
		}
	}
	sort.Sort(metricSetSorter(op.MetricValueSets))

	for _, l := range op.LogEntries {
		l.Timestamp = nil
		for _, s := range randomLogEntries {
			delete(l.GetStructPayload().Fields, s)
		}
		l.HttpRequest.Latency = nil
		l.HttpRequest.RequestSize = 0
		l.HttpRequest.ResponseSize = 0
		if l.GetStructPayload() != nil && l.GetStructPayload().Fields["response_code_detail"] != nil {
			l.GetStructPayload().Fields["response_code_detail"] = makeStringValue(sanitizeResponseCodeDetail(l.GetStructPayload().Fields["response_code_detail"].GetStringValue()))
		}
	}

	return nil
}

// UnmarshalCheckRequest returns proto CheckRequest given data.
func UnmarshalCheckRequest(data []byte) (*scpb.CheckRequest, error) {
	rr := &scpb.CheckRequest{}
	err := proto.Unmarshal(data, rr)
	if err != nil {
		return nil, err
	}
	return rr, nil
}

// UnmarshalQuotaRequest returns proto AllocateQuotaRequest given data.
func UnmarshalQuotaRequest(data []byte) (*scpb.AllocateQuotaRequest, error) {
	rr := &scpb.AllocateQuotaRequest{}
	err := proto.Unmarshal(data, rr)
	if err != nil {
		return nil, err
	}
	return rr, nil
}

// VerifyCheck verify if the response body is the expected CheckRequest.
// If the verification fails, it returns an error.
func VerifyCheck(body []byte, ec *ExpectedCheck) error {
	got, err := UnmarshalCheckRequest(body)
	if err != nil {
		return err
	}
	if err := stripRandomFields(got.Operation, 1); err != nil {
		return err
	}

	want := CreateCheck(ec)

	if diff := ProtoDiff(&want, got); diff != "" {
		return fmt.Errorf("Diff (-want +got):\n%v", diff)
	}

	return nil
}

// UnmarshalReportRequest returns proto ReportRequest given data.
func UnmarshalReportRequest(data []byte) (*scpb.ReportRequest, error) {
	rr := &scpb.ReportRequest{}
	err := proto.Unmarshal(data, rr)
	if err != nil {
		return nil, err
	}
	return rr, nil
}

// VerifyReportRequestOperationLabel verifies whether a ReportRequest has the correct
// value for the label specified
func VerifyReportRequestOperationLabel(body []byte, label, value string) error {
	got, err := UnmarshalReportRequest(body)
	if err != nil {
		return err
	}

	if len(got.Operations) == 0 {
		return fmt.Errorf("Report is missing Operations")

	}

	for _, op := range got.Operations {
		if gotValue, ok := op.Labels[label]; ok {
			if gotValue != value {
				return fmt.Errorf("Mismatched value for label %v:\nWant %v\nGot %v",
					label, value, gotValue)
			}
			return nil
		}
	}

	return fmt.Errorf("No operations contained label %v", label)
}

// VerifyReport verify if the response body is the expected ReportRequest.
// If the verification fails, it returns an error.
func VerifyReport(body []byte, er *ExpectedReport) error {
	got, err := UnmarshalReportRequest(body)
	if err != nil {
		return err
	}

	if er.ApiKeyInOperationAndLogEntry != "" && er.ApiKeyInLogEntryOnly != "" {
		return fmt.Errorf("cannot set both `ApiKeyInOperationAndLogEntry` and `ApiKeyInLogEntryOnly`, they imply different api key validity")
	}
	if er.ApiKeyInOperationAndLogEntry != "" && er.JwtAuthCredentialId != "" {
		return fmt.Errorf("cannot set both `ApiKeyInOperationAndLogEntry` and `JwtAuthCredentialId`, they imply different api key validity")
	}

	var n int64
	if er.Aggregate > 1 {
		n = er.Aggregate
	} else {
		n = 1
	}
	for _, op := range got.Operations {
		if err := stripRandomFields(op, n); err != nil {
			return err
		}
	}

	want := CreateReport(er)

	if er.Aggregate > 1 {
		AggregateReport(&want, er.Aggregate)
	}

	if diff := ProtoDiff(&want, got); diff != "" {
		return fmt.Errorf("Diff (-want +got):\n%v", diff)
	}
	return nil
}

// VerifyQuota verify if the response body is the expected AllocateQuotaRequest.
// If the verification fails, it returns an error.
func VerifyQuota(body []byte, er *ExpectedQuota) error {
	got, err := UnmarshalQuotaRequest(body)
	if err != nil {
		return err
	}

	got.AllocateOperation.OperationId = ""

	quotaMetrics := []*scpb.MetricValueSet{}
	for key, val := range er.QuotaMetrics {
		quotaMetrics = append(quotaMetrics, &scpb.MetricValueSet{
			MetricName: key,
			MetricValues: []*scpb.MetricValue{
				{
					Value: &scpb.MetricValue_Int64Value{
						Int64Value: val,
					},
				},
			},
		})
	}
	sort.Slice(quotaMetrics, func(i, j int) bool {
		return quotaMetrics[i].MetricName < quotaMetrics[j].MetricName
	})
	sort.Slice(got.AllocateOperation.QuotaMetrics, func(i, j int) bool {
		return got.AllocateOperation.QuotaMetrics[i].MetricName < got.AllocateOperation.QuotaMetrics[j].MetricName
	})

	want := scpb.AllocateQuotaRequest{
		ServiceName: er.ServiceName,
		AllocateOperation: &scpb.QuotaOperation{
			MethodName:   er.MethodName,
			ConsumerId:   er.ConsumerID,
			QuotaMetrics: quotaMetrics,
			QuotaMode:    er.QuotaMode,
			Labels: map[string]string{
				"servicecontrol.googleapis.com/service_agent": fmt.Sprintf("ESPv2/%s", ESPv2Version()),
				"servicecontrol.googleapis.com/user_agent":    "ESPv2",
				"servicecontrol.googleapis.com/caller_ip":     "127.0.0.1",
			},
		},
		ServiceConfigId: er.ServiceConfigID,
	}
	if diff := ProtoDiff(&want, got); diff != "" {
		return fmt.Errorf("Diff (-want +got):\n%v", diff)
	}
	return nil
}

// AggregateReport aggregates N report body into one, as
// all metric values * N, and its LowEntries appended N times.
func AggregateReport(pb *scpb.ReportRequest, n int64) {
	for _, op := range pb.Operations {
		for _, m := range op.MetricValueSets {
			for _, v := range m.MetricValues {
				switch x := v.Value.(type) {
				case *scpb.MetricValue_Int64Value:
					x.Int64Value *= n
				case *scpb.MetricValue_DistributionValue:
					dist := x.DistributionValue
					dist.Count *= n
					bs := make([]int64, len(dist.BucketCounts))
					for i := 0; i < len(dist.BucketCounts); i++ {
						bs[i] = n * dist.BucketCounts[i]
					}
					dist.BucketCounts = bs
				default:
				}
			}
		}
		if op.LogEntries != nil {
			logs := []*scpb.LogEntry{}
			// Duplicate logEntry N times.
			for i := 0; i < int(n); i++ {
				logs = append(logs, op.LogEntries[0])
			}
			op.LogEntries = logs
		}
	}
}

func CheckScRequest(t *testing.T, scRequests []*ServiceRequest, wantScRequests []interface{}, desc string) {
	t.Helper()

	for i, wantScRequest := range wantScRequests {
		scRequest := scRequests[i]
		reqBody := scRequest.ReqBody
		switch wantScRequest.(type) {
		case *ExpectedCheck:
			if scRequest.ReqType != CheckRequest {
				t.Errorf("Test (%s): failed, service control request %v: should be Check", desc, i)
			}
			if err := VerifyCheck(reqBody, wantScRequest.(*ExpectedCheck)); err != nil {
				t.Errorf("Test (%s): failed,  %v", desc, err)
			}
		case *ExpectedQuota:
			if scRequest.ReqType != QuotaRequest {
				t.Errorf("Test (%s): failed, service control request %v: should be Quota", desc, i)
			}
			if err := VerifyQuota(reqBody, wantScRequest.(*ExpectedQuota)); err != nil {
				t.Errorf("Test (%s): failed,  %v", desc, err)
			}
		case *ExpectedReport:
			if scRequest.ReqType != ReportRequest {
				t.Errorf("Test (%s): failed, service control request %v: should be Report", desc, i)
			}
			if err := VerifyReport(reqBody, wantScRequest.(*ExpectedReport)); err != nil {
				t.Errorf("Test (%s): failed,  %v", desc, err)
			}
		default:
			t.Fatalf("Test (%s): failed, unknown service control response type", desc)
		}
	}
}

func CheckAPIKey(t *testing.T, scCheck *ServiceRequest, wantApiKey string, desc string) {
	if scCheck.ReqType != CheckRequest {
		t.Errorf("Test (%s): failed, the service control request should be Check", desc)
	}

	body := scCheck.ReqBody
	got, err := UnmarshalCheckRequest(body)
	if err != nil {
		t.Fatalf("Test (%s): failed, %v: ", desc, err)
	}

	if gotApiKey := got.Operation.ConsumerId[8:]; gotApiKey != wantApiKey {
		t.Errorf("Test (%s): failed, expected apiKey: %s, got %s", desc, wantApiKey, gotApiKey)
	}
}

func VerifyServiceControlResp(desc string, wantScRequests []interface{}, scRequests []*ServiceRequest) error {
	for i, wantScRequest := range wantScRequests {
		reqBody := scRequests[i].ReqBody
		switch wantScRequest.(type) {
		case *ExpectedCheck:
			if scRequests[i].ReqType != CheckRequest {
				return fmt.Errorf("Test Desc(%s): service control request %v: should be Check", desc, i)
			}
			if err := VerifyCheck(reqBody, wantScRequest.(*ExpectedCheck)); err != nil {
				return err
			}
		case *ExpectedReport:
			if scRequests[i].ReqType != ReportRequest {
				return fmt.Errorf("Test Desc(%s): service control request %v: should be Report", desc, i)
			}
			if err := VerifyReport(reqBody, wantScRequest.(*ExpectedReport)); err != nil {
				return err
			}
		default:
			return fmt.Errorf("Test Desc(%s): unknown service control response type", desc)
		}
	}
	return nil
}

// ServiceControlExpectation describes expected fields in Service Control v1
// CheckRequest and ReportRequest payloads. OperationName is required and must
// be non-empty. Other zero-valued fields are not checked unless
// ExpectEmptyConsumerID is true, which asserts that ConsumerId is empty.
type ServiceControlExpectation struct {
	OperationName         string
	ConsumerID            string
	ExpectEmptyConsumerID bool
	HTTPMethod            string
	HTTPStatus            int
	AuthHeader            string
}

func validateServiceControlExpectation(want ServiceControlExpectation) error {
	if want.OperationName == "" {
		return fmt.Errorf("ServiceControlExpectation.OperationName must be non-empty")
	}
	if want.ExpectEmptyConsumerID && want.ConsumerID != "" {
		return fmt.Errorf("ServiceControlExpectation cannot set both ExpectEmptyConsumerID and ConsumerID (%q)", want.ConsumerID)
	}
	return nil
}

// VerifyCheckRequest validates a single Service Control CheckRequest against
// want. OperationName must be non-empty.
func VerifyCheckRequest(req *ServiceRequest, want ServiceControlExpectation) error {
	if err := validateServiceControlExpectation(want); err != nil {
		return err
	}
	if req == nil {
		return fmt.Errorf("service control Check request is nil")
	}
	if req.ReqType != CheckRequest {
		return fmt.Errorf("service control request type = %v, want CheckRequest (%v)", req.ReqType, CheckRequest)
	}
	if want.AuthHeader != "" {
		if got := req.ReqHeader.Get("Authorization"); got != want.AuthHeader {
			return fmt.Errorf("CheckRequest Authorization header = %q, want %q", got, want.AuthHeader)
		}
	}
	checkReq, err := UnmarshalCheckRequest(req.ReqBody)
	if err != nil {
		return fmt.Errorf("unmarshaling CheckRequest: %v", err)
	}
	op := checkReq.GetOperation()
	if op.GetOperationName() != want.OperationName {
		return fmt.Errorf("CheckRequest OperationName = %q, want %q", op.GetOperationName(), want.OperationName)
	}
	if want.ExpectEmptyConsumerID && op.GetConsumerId() != "" {
		return fmt.Errorf("CheckRequest ConsumerId = %q, want empty", op.GetConsumerId())
	}
	if want.ConsumerID != "" && op.GetConsumerId() != want.ConsumerID {
		return fmt.Errorf("CheckRequest ConsumerId = %q, want %q", op.GetConsumerId(), want.ConsumerID)
	}
	return nil
}

// VerifyReportRequest validates a single Service Control ReportRequest against
// want. OperationName must be non-empty. A single-request report may contain
// either 1 primary operation or 2 operations when ESPv2 emits a matching
// by_consumer companion operation (same OperationName and ConsumerId,
// serviceruntime.googleapis.com/consumer_project label, and 0 log entries).
func VerifyReportRequest(req *ServiceRequest, want ServiceControlExpectation) error {
	if err := validateServiceControlExpectation(want); err != nil {
		return err
	}
	if req == nil {
		return fmt.Errorf("service control Report request is nil")
	}
	if req.ReqType != ReportRequest {
		return fmt.Errorf("service control request type = %v, want ReportRequest (%v)", req.ReqType, ReportRequest)
	}
	if want.AuthHeader != "" {
		if got := req.ReqHeader.Get("Authorization"); got != want.AuthHeader {
			return fmt.Errorf("ReportRequest Authorization header = %q, want %q", got, want.AuthHeader)
		}
	}
	reportReq, err := UnmarshalReportRequest(req.ReqBody)
	if err != nil {
		return fmt.Errorf("unmarshaling ReportRequest: %v", err)
	}
	ops := reportReq.GetOperations()
	if len(ops) == 0 || len(ops) > 2 {
		return fmt.Errorf("ReportRequest has %d operations, want 1 (or 2 with matching by_consumer operation)", len(ops))
	}
	op := ops[0]
	if len(ops) == 2 {
		primary, companion := ops[0], ops[1]
		if len(primary.GetLogEntries()) == 0 && len(companion.GetLogEntries()) > 0 {
			primary, companion = companion, primary
		}
		if len(companion.GetLogEntries()) != 0 ||
			companion.GetLabels()["serviceruntime.googleapis.com/consumer_project"] == "" ||
			companion.GetOperationName() != primary.GetOperationName() ||
			companion.GetConsumerId() != primary.GetConsumerId() {
			return fmt.Errorf("ReportRequest has 2 operations, but second operation (%q, consumer %q, log entries %d) is not a matching by_consumer companion for (%q, consumer %q)",
				companion.GetOperationName(), companion.GetConsumerId(), len(companion.GetLogEntries()),
				primary.GetOperationName(), primary.GetConsumerId())
		}
		op = primary
	}
	if op.GetOperationName() != want.OperationName {
		return fmt.Errorf("ReportRequest OperationName = %q, want %q", op.GetOperationName(), want.OperationName)
	}
	if want.ExpectEmptyConsumerID && op.GetConsumerId() != "" {
		return fmt.Errorf("ReportRequest ConsumerId = %q, want empty", op.GetConsumerId())
	}
	if want.ConsumerID != "" && op.GetConsumerId() != want.ConsumerID {
		return fmt.Errorf("ReportRequest ConsumerId = %q, want %q", op.GetConsumerId(), want.ConsumerID)
	}
	if want.HTTPMethod != "" || want.HTTPStatus != 0 {
		if len(op.GetLogEntries()) != 1 {
			return fmt.Errorf("ReportRequest operation %q has %d log entries, want 1", op.GetOperationName(), len(op.GetLogEntries()))
		}
		httpReq := op.GetLogEntries()[0].GetHttpRequest()
		if want.HTTPMethod != "" && httpReq.GetRequestMethod() != want.HTTPMethod {
			return fmt.Errorf("ReportRequest HTTP method = %q, want %q", httpReq.GetRequestMethod(), want.HTTPMethod)
		}
		if want.HTTPStatus != 0 && int(httpReq.GetStatus()) != want.HTTPStatus {
			return fmt.Errorf("ReportRequest HTTP status = %d, want %d", httpReq.GetStatus(), want.HTTPStatus)
		}
	}
	return nil
}

// VerifyCheckAndReportRequests validates a 2-element slice containing a
// CheckRequest followed by a ReportRequest against want.
func VerifyCheckAndReportRequests(reqs []*ServiceRequest, want ServiceControlExpectation) error {
	if len(reqs) != 2 {
		return fmt.Errorf("service control request count = %d, want 2 (Check + Report)", len(reqs))
	}
	if err := VerifyCheckRequest(reqs[0], want); err != nil {
		return err
	}
	return VerifyReportRequest(reqs[1], want)
}
