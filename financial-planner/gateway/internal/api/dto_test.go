package api_test

import (
	"encoding/json"
	"gateway/internal/api"
	pb "gateway/ledger/v1"
	"google.golang.org/protobuf/proto"
	"reflect"
	"testing"
)

func jsonValue(t *testing.T, s string) any {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(s), &value); err != nil {
		t.Fatal(err)
	}
	return value
}
func assertJSON(t *testing.T, value any, want string) {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(jsonValue(t, string(encoded)), jsonValue(t, want)) {
		t.Fatalf("JSON=%s want=%s", encoded, want)
	}
}
func TestDTOConversion(t *testing.T) {
	t.Parallel()
	var tx api.CreateTransactionRequest
	if err := json.Unmarshal([]byte(`{"id":999,"amount":125.5,"category":"Food","description":"Lunch","date":"2026-11-02"}`), &tx); err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(tx.ToProto(), &pb.CreateTransactionRequest{Amount: 125.5, Category: "Food", Description: "Lunch", Date: "2026-11-02"}) {
		t.Fatal(tx.ToProto())
	}
	assertJSON(t, api.NewTransactionResponse(&pb.Transaction{Id: 7, Amount: 125.5, Category: "Food", Description: "Lunch", Date: "2026-11-02"}), `{"id":7,"amount":125.5,"category":"Food","description":"Lunch","date":"2026-11-02"}`)
	var budget api.CreateBudgetRequest
	if err := json.Unmarshal([]byte(`{"category":"Food","limit":2000,"period":"ignored"}`), &budget); err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(budget.ToProto(), &pb.CreateBudgetRequest{Category: "Food", Limit: 2000}) {
		t.Fatal(budget.ToProto())
	}
	assertJSON(t, api.NewBudgetResponse(&pb.Budget{Category: "Food", Limit: 2000, Period: "month"}), `{"category":"Food","limit":2000,"period":"month"}`)
	assertJSON(t, api.NewReportSummaryResponse(nil), `{}`)
}
