package danfe

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/request"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/aws/aws-sdk-go/service/dynamodb/dynamodbiface"
)

func manualFixture(t *testing.T) (Service, *memoryStore, string, string, ManualItemCreateRequest) {
	t.Helper()
	ctx := context.Background()
	s, db, key := setup(t)
	s.Logs = "logs"
	s.SiteURL = "https://example.test"
	c, err := s.SaveCustomer(ctx, "", Record{"name": "Cliente manual"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	o, err := s.CreateOrder(ctx, "VER5", key, "admin")
	if err != nil {
		t.Fatal(err)
	}
	cost, spread := int64(1000), float64(30)
	in := ManualItemCreateRequest{Code: "004545", Color: "001245", Size: "P", Description: "Descrição manual", Barcode: "7900333644762", Quantity: 3, ValueCents: 2500, PriceMode: "manual", CostCents: &cost, Spread: &spread, RequestID: "manual-entry-001", DryRun: true}
	return s, db, str(o, "id"), str(c, "id"), in
}
func saveManual(t *testing.T, s Service, oid, cid string, in ManualItemCreateRequest) ManualItemCreateRequest {
	t.Helper()
	in.DryRun = true
	p, err := s.AddManualItems(context.Background(), oid, cid, in, "admin")
	if err != nil {
		t.Fatal(err)
	}
	in.DryRun = false
	in.PreviewToken = str(p, "preview_token")
	if _, err = s.AddManualItems(context.Background(), oid, cid, in, "admin"); err != nil {
		t.Fatal(err)
	}
	return in
}
func TestManualCreationIsReadOnlyUntilConfirmedAndKeepsIndividualUnits(t *testing.T) {
	ctx := context.Background()
	s, db, oid, cid, in := manualFixture(t)
	before := len(db.data)
	preview, err := s.AddManualItems(ctx, oid, cid, in, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if len(db.data) != before || cents(preview, "total_sale_price_cents") != 3900 {
		t.Fatal(preview)
	}
	in = saveManual(t, s, oid, cid, in)
	rows, err := s.clientOrderRows(ctx, oid, cid)
	if err != nil || len(rows) != 3 {
		t.Fatal(rows, err)
	}
	seen := map[string]bool{}
	for _, r := range rows {
		if seen[str(r, "id")] || r["bipado"] == true || str(r, "source") != "manual_entry" {
			t.Fatal(r)
		}
		seen[str(r, "id")] = true
		if _, err = itemSK(str(r, "id")); err != nil {
			t.Fatal(err)
		}
	}
	doc, err := s.ClientOrderDocument(ctx, oid, cid, nil)
	if err != nil || cents(doc, "total_sale_price_cents") != 3900 {
		t.Fatal(doc, err)
	}
	for _, r := range records(doc["items"]) {
		if str(r, "code") != "004545" || str(r, "color") != "001245" || str(r, "description") != "Descrição manual" || str(r, "barcode") != in.Barcode || cents(r, "cost_price_cents") != 1000 {
			t.Fatal(r)
		}
	}
	result, err := s.AddManualItems(ctx, oid, cid, in, "admin")
	if err != nil || result["already_created"] != true {
		t.Fatal(result, err)
	}
	in.Quantity++
	if _, err = s.AddManualItems(ctx, oid, cid, in, "admin"); !errors.Is(err, ErrConflict) {
		t.Fatal("idempotency reused with different payload", err)
	}
}
func TestManualPricesRemainManualWhenXMLArrivesAndCSVChoiceStillApplies(t *testing.T) {
	ctx := context.Background()
	s, _, oid, cid, in := manualFixture(t)
	in.UseCSVPrice = true
	saveManual(t, s, oid, cid, in)
	key := strings.Repeat("3", 44)
	xml := strings.ReplaceAll(string(pricingXML(key, "99.00")), "47107.P.000106", "004545.P.001245")
	if _, err := s.ImportXML(ctx, fileRequest([]byte(xml), "TEST#2026#summer", oid), "admin"); err != nil {
		t.Fatal(err)
	}
	rows, _ := s.clientOrderRows(ctx, oid, cid)
	linked, err := s.invoiceMatches(ctx, rows[0])
	if err != nil || len(linked) != 1 {
		t.Fatal("test must exercise an actual matching XML", linked, err)
	}
	doc, err := s.ClientOrderDocument(ctx, oid, cid, nil)
	if err != nil || cents(doc, "total_sale_price_cents") != 9750 {
		t.Fatal(doc, err)
	}
	for _, r := range records(doc["items"]) {
		if cents(r, "cost_price_cents") != 1000 || cents(r, "sale_price_cents") != 3250 || cents(r, "value_cents") != 2500 {
			t.Fatal(r)
		}
	}
}
func TestAutomaticManualEntryUsesExistingPricingAndRejectsStalePreview(t *testing.T) {
	ctx := context.Background()
	s, db, oid, cid, in := manualFixture(t)
	in.PriceMode = "automatic"
	in.CostCents = nil
	in.Spread = nil
	in.Quantity = 1
	p, err := s.AddManualItems(ctx, oid, cid, in, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if cents(p["item"].(Record), "sale_price_cents") != 2500 {
		t.Fatal(p)
	}
	c, _ := db.Get(ctx, s.Customers, "CLIENT#"+cid, "META")
	c["revision"] = revision(c) + 1
	_ = db.Put(ctx, s.Customers, c, false)
	in.DryRun = false
	in.PreviewToken = str(p, "preview_token")
	if _, err = s.AddManualItems(ctx, oid, cid, in, "admin"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	saveManual(t, s, oid, cid, in)
}
func TestManualBarcodeWorksWithoutXMLAndNewItemsInvalidateOldPrintingSnapshots(t *testing.T) {
	ctx := context.Background()
	s, _, oid, cid, in := manualFixture(t)
	saveManual(t, s, oid, cid, in)
	v, err := s.PrintingLookup(ctx, Record{"request_id": "manual-barcode-lookup", "ean": in.Barcode, "kind": "order"}, "admin")
	if err != nil || (str(v, "status") != "needs_selection" && str(v, "status") != "ready") {
		t.Fatal(v, err)
	}
	v, err = s.SelectPrinting(ctx, str(v, "id"), Record{"order_id": oid, "client_id": cid}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := v["document"].(Record)
	if cents(snapshot, "total_sale_price_cents") != 3900 {
		t.Fatal(snapshot)
	}
	in.RequestID = "another-manual-entry"
	in.Quantity = 1
	saveManual(t, s, oid, cid, in)
	if _, err = s.PreparePrint(ctx, str(v, "id"), Record{"request_id": "old-print", "transport": "mock"}, "admin"); err == nil || !strings.Contains(err.Error(), "editados") {
		t.Fatal("old snapshot was printable", err)
	}
}
func TestManualCreationValidationDoesNotWriteInvalidItems(t *testing.T) {
	s, db, oid, cid, base := manualFixture(t)
	before := len(db.data)
	for _, change := range []func(*ManualItemCreateRequest){func(in *ManualItemCreateRequest) { in.Quantity = 0 }, func(in *ManualItemCreateRequest) { in.Quantity = 81 }, func(in *ManualItemCreateRequest) { in.Code = "bad#code" }, func(in *ManualItemCreateRequest) { in.Color = "" }, func(in *ManualItemCreateRequest) { in.ValueCents = -1 }, func(in *ManualItemCreateRequest) { in.Barcode = "123" }, func(in *ManualItemCreateRequest) { in.Spread = nil }, func(in *ManualItemCreateRequest) { in.PriceMode = "automatic" }} {
		in := base
		change(&in)
		if _, err := s.AddManualItems(context.Background(), oid, cid, in, "admin"); err == nil {
			t.Fatal("accepted invalid input", in)
		}
		if len(db.data) != before {
			t.Fatal("invalid input wrote data")
		}
	}
}

type capturedAtomic struct {
	dynamodbiface.DynamoDBAPI
	input *dynamodb.TransactWriteItemsInput
}

func (c *capturedAtomic) TransactWriteItemsWithContext(_ aws.Context, input *dynamodb.TransactWriteItemsInput, _ ...request.Option) (*dynamodb.TransactWriteItemsOutput, error) {
	c.input = input
	return &dynamodb.TransactWriteItemsOutput{}, nil
}
func TestAtomicWritesGuardTheMergeLockAndAdvanceTheOrderRevision(t *testing.T) {
	api := &capturedAtomic{}
	store := DynamoStore{DB: api}
	if err := store.Atomic(context.Background(), []Change{{Table: "orders", Item: Record{"pk": "ORDER#o1", "sk": "CLIENT#c1"}, Revision: 2}}); err != nil {
		t.Fatal(err)
	}
	if len(api.input.TransactItems) != 2 || api.input.TransactItems[1].Update == nil || !strings.Contains(aws.StringValue(api.input.TransactItems[1].Update.UpdateExpression), "ADD") {
		t.Fatal(api.input)
	}
	if err := store.Atomic(context.Background(), []Change{{Table: "orders", Item: Record{"pk": "ORDER#o1", "sk": "META", "revision": 3}, Revision: 2, OperationID: "merge-1"}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(aws.StringValue(api.input.TransactItems[0].Put.ConditionExpression), "#lock = :operation") {
		t.Fatal(api.input)
	}
}
