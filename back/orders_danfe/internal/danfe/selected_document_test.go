package danfe

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

func TestSelectedDocumentUsesOnlyChosenUnitsAndSavedPrices(t *testing.T) {
	ctx := context.Background()
	s, db, oid, _, items := editableFixture(t)
	cid := str(items[0], "client_id")
	if _, err := s.SaveClientPricing(ctx, oid, cid, ClientPricingRequest{Items: []ItemPricingChoice{pricingChoice(items[0], true)}}, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveReceiptSettings(ctx, oid, cid, Record{"installments": 5}, "admin"); err != nil {
		t.Fatal(err)
	}
	writes := db.writes
	selected, err := s.ClientSelectedOrderDocument(ctx, oid, cid, SelectedDocumentRequest{ItemIDs: []string{str(items[0], "id")}})
	if err != nil {
		t.Fatal(err)
	}
	rows := records(selected["items"])
	if len(rows) != 1 || str(rows[0], "id") != str(items[0], "id") || cents(selected, "total_sale_price_cents") != 129870 || cents(selected, "installments") != 5 || str(selected, "export_scope") != "selected" {
		t.Fatal("incorrect selected subtotal or settings", selected)
	}
	full, err := s.ClientOrderDocument(ctx, oid, cid, nil)
	if err != nil || len(records(full["items"])) != 2 || cents(full, "total_sale_price_cents") != 131170 || str(full, "export_scope") != "" {
		t.Fatal("full order changed", full, err)
	}
	all, err := s.ClientSelectedOrderDocument(ctx, oid, cid, SelectedDocumentRequest{ItemIDs: []string{str(items[0], "id"), str(items[1], "id")}})
	if err != nil || len(records(all["items"])) != 2 || cents(all, "total_sale_price_cents") != 131170 {
		t.Fatal("repeated units lost", all, err)
	}
	if db.writes != writes {
		t.Fatal("selection changed price, scan, reservation or printing state")
	}
}

func TestSelectedDocumentRetainsZeroValuedCheckedUnit(t *testing.T) {
	ctx := context.Background()
	s, db, oid, _, items := editableFixture(t)
	cid, id := str(items[0], "client_id"), str(items[0], "id")
	sk, _ := itemSK(id)
	r := db.data[s.Orders+"|ORDER#"+oid+"|"+sk]
	r["value_cents"], r["use_csv_price"], r["bipado"], r["reservation_id"] = int64(0), true, true, "pending-print"
	r["bipado_at"] = "2026-12-09T10:00:00Z"
	writes := db.writes
	doc, err := s.ClientSelectedOrderDocument(ctx, oid, cid, SelectedDocumentRequest{ItemIDs: []string{id}})
	if err != nil || len(records(doc["items"])) != 1 || cents(doc, "total_sale_price_cents") != 0 {
		t.Fatal(doc, err)
	}
	got := records(doc["items"])[0]
	if got["bipado"] != true || str(got, "bipado_at") != str(r, "bipado_at") || cents(got, "sale_price_cents") != 0 {
		t.Fatal(got)
	}
	if db.writes != writes || str(r, "reservation_id") != "pending-print" {
		t.Fatal("read changed reservation")
	}
}

func TestSelectedDocumentRejectsMissingForeignDuplicateAndUncommittedItems(t *testing.T) {
	ctx := context.Background()
	s, db, oid, _, items := editableFixture(t)
	cid, id := str(items[0], "client_id"), str(items[0], "id")
	all, _ := s.OrderDetail(ctx, oid, nil, 100)
	foreign := ""
	for _, r := range records(all["items"]) {
		if str(r, "client_id") != cid {
			foreign = str(r, "id")
		}
	}
	if foreign == "" {
		t.Fatal("fixture must contain another customer")
	}
	writes := db.writes
	for _, ids := range [][]string{nil, {}, {id, id}, {foreign}, {id, foreign}, {"invalid"}, {"ffffffffffffffffffffffffffffffff-000001"}} {
		if _, err := s.ClientSelectedOrderDocument(ctx, oid, cid, SelectedDocumentRequest{ItemIDs: ids}); err == nil {
			t.Fatal("invalid selection accepted", ids)
		}
	}
	if _, err := s.ClientSelectedOrderDocument(ctx, "wrong-order", cid, SelectedDocumentRequest{ItemIDs: []string{id}}); err == nil {
		t.Fatal("wrong order accepted")
	}
	sk, _ := itemSK(id)
	r, _ := db.Get(ctx, s.Orders, "ORDER#"+oid, sk)
	db.data[s.Orders+"|ORDER#"+oid+"|IMPORT#"+str(r, "import_id")]["status"] = "processing"
	if _, err := s.ClientSelectedOrderDocument(ctx, oid, cid, SelectedDocumentRequest{ItemIDs: []string{id}}); err == nil {
		t.Fatal("uncommitted item accepted")
	}
	if db.writes != writes {
		t.Fatal("failed selection wrote state")
	}
}

func TestSelectedDocumentRoutePreservesGETAndValidatesPOST(t *testing.T) {
	ctx := context.Background()
	s, _, oid, _, items := editableFixture(t)
	cid, id := str(items[0], "client_id"), str(items[0], "id")
	path := fmt.Sprintf("/orders-manual/%s/clients/%s/document", oid, cid)
	for _, body := range []string{`{}`, `{"item_ids":[]}`, `{"item_ids":null}`, `{"item_ids":[1]}`, `{"item_ids":[],"price":10}`, `{} {}`} {
		res := Serve(ctx, s, events.APIGatewayProxyRequest{HTTPMethod: "POST", Path: path, Body: body}, "admin")
		if res.StatusCode != 400 {
			t.Fatal(res)
		}
	}
	b, _ := json.Marshal(SelectedDocumentRequest{ItemIDs: []string{id}})
	res := Serve(ctx, s, events.APIGatewayProxyRequest{HTTPMethod: "POST", Path: path, Body: string(b)}, "admin")
	var selected Record
	_ = json.Unmarshal([]byte(res.Body), &selected)
	if res.StatusCode != 200 || len(records(selected["items"])) != 1 || cents(selected, "total_sale_price_cents") != 1300 {
		t.Fatal(res)
	}
	res = Serve(ctx, s, events.APIGatewayProxyRequest{HTTPMethod: "GET", Path: path}, "admin")
	var full Record
	_ = json.Unmarshal([]byte(res.Body), &full)
	if res.StatusCode != 200 || len(records(full["items"])) != 2 || cents(full, "total_sale_price_cents") != 2600 {
		t.Fatal(res)
	}
}
