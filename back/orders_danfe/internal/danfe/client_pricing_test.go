package danfe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

func pricingChoice(r Record, value bool) ItemPricingChoice {
	rev := revision(r)
	return ItemPricingChoice{ID: str(r, "id"), ExpectedRevision: &rev, UseCSVPrice: &value}
}

func TestClientPricingPreservesCostAndCheckedStateAndUsesSelectedCSV(t *testing.T) {
	ctx := context.Background()
	s, db, oid, _, items := editableFixture(t)
	r, other := items[0], items[1]
	cid := str(r, "client_id")
	sk, _ := itemSK(str(r, "id"))
	stored := db.data[s.Orders+"|ORDER#"+oid+"|"+sk]
	stored["bipado"], stored["bipado_at"] = true, "2026-12-09T10:00:00Z"
	result, err := s.SaveClientPricing(ctx, oid, cid, ClientPricingRequest{Items: []ItemPricingChoice{pricingChoice(r, true)}}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	got := records(result["items"])[0]
	if cents(got, "cost_price_cents") != 1000 || cents(got, "sale_price_cents") != 129870 || cents(got, "sale_base_cents") != 99900 || got["use_csv_price"] != true || got["bipado"] != true || str(got, "bipado_at") != "2026-12-09T10:00:00Z" {
		t.Fatal("CSV override changed cost or scan state", got)
	}
	untouched, err := s.prices(ctx).manual(other)
	if err != nil || cents(untouched, "sale_price_cents") != 1300 {
		t.Fatal(untouched, err)
	}
	if _, err = s.SaveClientPricing(ctx, oid, cid, ClientPricingRequest{Items: []ItemPricingChoice{pricingChoice(r, false)}}, "admin"); !errors.Is(err, ErrConflict) {
		t.Fatal("stale revision accepted", err)
	}
	percent := 50.0
	if _, err = s.UpdateInvoiceSpread(ctx, strings.Repeat("4", 44), &percent, "admin"); err != nil {
		t.Fatal(err)
	}
	live, _ := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, sk)
	got, err = s.prices(ctx).manual(live)
	if err != nil || cents(got, "sale_price_cents") != 149850 {
		t.Fatal("override ignored current spread", got, err)
	}
	result, err = s.SaveClientPricing(ctx, oid, cid, ClientPricingRequest{Items: []ItemPricingChoice{pricingChoice(live, false)}}, "admin")
	if err != nil || cents(records(result["items"])[0], "sale_price_cents") != 1500 {
		t.Fatal("uncheck did not restore cost", result, err)
	}
	audits := 0
	for _, row := range db.data {
		if str(row, "event") == "manual_pricing_updated" {
			audits++
		}
	}
	if audits != 2 {
		t.Fatal("missing atomic audit", audits)
	}
}

func TestSelectedBlankCSVIsZeroEvenWithXMLCost(t *testing.T) {
	ctx := context.Background()
	s, _, oid, k, items := editableFixture(t)
	cid := str(items[0], "client_id")
	req := fileRequest([]byte("COD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE\n47107;106;P;;Maria\n"), k, oid)
	req.ClientResolutions = map[string]string{"MARIA": cid}
	if _, err := s.ImportCSV(ctx, req, "admin"); err != nil {
		t.Fatal(err)
	}
	detail, err := s.ClientOrders(ctx, cid, nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range records(detail["items"]) {
		if cents(row, "value_cents") != 0 {
			continue
		}
		result, err := s.SaveClientPricing(ctx, oid, cid, ClientPricingRequest{Items: []ItemPricingChoice{pricingChoice(row, true)}}, "admin")
		if err != nil {
			t.Fatal(err)
		}
		item := records(result["items"])[0]
		if cents(item, "sale_price_cents") != 0 || cents(item, "cost_price_cents") != 1000 || cents(item, "sale_base_cents") != 0 {
			t.Fatal(item)
		}
		return
	}
	t.Fatal("zero-valued imported row missing")
}

func TestPricingBatchRejectsForeignReservedAndStaleUnitsWithoutPartialWrites(t *testing.T) {
	ctx := context.Background()
	for _, scenario := range []string{"foreign", "reserved", "stale", "duplicate", "missing_option"} {
		t.Run(scenario, func(t *testing.T) {
			s, db, oid, _, items := editableFixture(t)
			a, b := pricingChoice(items[0], true), pricingChoice(items[1], true)
			sk, _ := itemSK(b.ID)
			stored := db.data[s.Orders+"|ORDER#"+oid+"|"+sk]
			switch scenario {
			case "foreign":
				stored["client_id"] = "other"
			case "reserved":
				stored["reservation_id"] = "pending-print"
			case "stale":
				stored["revision"] = 1
			case "duplicate":
				b = a
			case "missing_option":
				b.UseCSVPrice = nil
			}
			writes := db.writes
			if _, err := s.SaveClientPricing(ctx, oid, str(items[0], "client_id"), ClientPricingRequest{Items: []ItemPricingChoice{a, b}}, "admin"); err == nil {
				t.Fatal("invalid batch accepted")
			}
			if db.writes != writes {
				t.Fatal("invalid batch wrote partial state")
			}
		})
	}
}

func TestPricingConflictDoesNotOverwriteConcurrentScan(t *testing.T) {
	ctx := context.Background()
	s, db, oid, _, items := editableFixture(t)
	r := items[0]
	sk, _ := itemSK(str(r, "id"))
	s.DB = &itemRaceStore{Store: db, beforeAtomic: func() {
		live := db.data[s.Orders+"|ORDER#"+oid+"|"+sk]
		live["revision"], live["bipado"] = 1, true
	}}
	if _, err := s.SaveClientPricing(ctx, oid, str(r, "client_id"), ClientPricingRequest{Items: []ItemPricingChoice{pricingChoice(r, true)}}, "admin"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	live, _ := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, sk)
	if live["bipado"] != true || live["use_csv_price"] == true {
		t.Fatal("concurrent scan lost", live)
	}
}

type staleClientIndexStore struct {
	Store
	row Record
}

func (s staleClientIndexStore) Page(ctx context.Context, table, index, pk, prefix string, limit int, cursor string) ([]Record, string, error) {
	if index == "g2" {
		return []Record{s.row}, "", nil
	}
	return s.Store.Page(ctx, table, index, pk, prefix, limit, cursor)
}

func TestClientFiltersReloadCanonicalPricingAndScanState(t *testing.T) {
	ctx := context.Background()
	s, db, oid, _, items := editableFixture(t)
	r := items[0]
	sk, _ := itemSK(str(r, "id"))
	raw, _ := db.Get(ctx, s.Orders, "ORDER#"+oid, sk)
	stale := clone(raw)
	raw["use_csv_price"], raw["bipado"], raw["revision"] = true, true, 1
	if err := db.Put(ctx, s.Orders, raw, false); err != nil {
		t.Fatal(err)
	}
	s.DB = staleClientIndexStore{Store: db, row: stale}
	detail, err := s.ClientOrders(ctx, str(r, "client_id"), map[string]string{"use_csv_price": "true", "checked": "true"}, 100)
	if err != nil {
		t.Fatal(err)
	}
	got := records(detail["items"])
	if len(got) != 1 || cents(got[0], "sale_price_cents") != 129870 || revision(got[0]) != 1 {
		t.Fatal("stale GSI data returned", detail)
	}
}

func TestClientFilteringPaginationAndExportUseAllMatchingRows(t *testing.T) {
	ctx := context.Background()
	s, db, k := setup(t)
	s.Logs = "logs"
	o, _ := s.CreateOrder(ctx, "Grande", k, "admin")
	oid := str(o, "id")
	csv := "COD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE\n"
	for n := 0; n < 111; n++ {
		code := "10000"
		if n == 0 || n == 55 || n == 110 {
			code = "99999"
		}
		csv += code + ";106;P;10;Maria\n"
	}
	if _, err := s.ImportCSV(ctx, fileRequest([]byte(csv), k, oid), "admin"); err != nil {
		t.Fatal(err)
	}
	d, _ := s.OrderDetail(ctx, oid, nil, 1)
	cid := str(records(d["items"])[0], "client_id")
	q := map[string]string{"code": "99999", "checked": "false", "use_csv_price": "false", "order_id": oid}
	ids := map[string]bool{}
	for pages := 0; ; pages++ {
		if pages > 20 {
			t.Fatal("pagination did not terminate")
		}
		page, err := s.ClientOrders(ctx, cid, q, 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range records(page["items"]) {
			if ids[str(row, "id")] {
				t.Fatal("duplicate unit")
			}
			ids[str(row, "id")] = true
		}
		q["cursor"] = str(page, "next_cursor")
		if q["cursor"] == "" {
			break
		}
		if _, err := s.ClientOrders(ctx, cid, map[string]string{"cursor": q["cursor"], "code": "other"}, 1); err == nil {
			t.Fatal("cursor accepted with other filters")
		}
	}
	if len(ids) != 3 {
		t.Fatal(ids)
	}
	writes := db.writes
	doc, err := s.ClientOrderDocument(ctx, oid, cid, q)
	if err != nil || len(records(doc["items"])) != 3 || cents(doc, "total_sale_price_cents") != 3000 || str(doc, "customer_name") != "MARIA" {
		t.Fatal(doc, err)
	}
	full, err := s.ClientOrderDocument(ctx, oid, cid, nil)
	if err != nil || len(records(full["items"])) != 111 {
		t.Fatal("export truncated", err)
	}
	if writes != db.writes {
		t.Fatal("export changed printing state")
	}
	if _, err := s.ClientOrders(ctx, cid, map[string]string{"use_csv_price": "invalid"}, 10); err == nil {
		t.Fatal("invalid checkbox filter accepted")
	}
}

func TestSavedPricingReachesReceiptAndInvalidatesOnlyNewPrints(t *testing.T) {
	ctx := context.Background()
	s, _, oid, _, items := editableFixture(t)
	s.SiteURL = "https://mundocolorestore.com"
	cid := str(items[0], "client_id")
	old, err := s.PrintingLookup(ctx, Record{"request_id": "old-csv-pricing", "ean": "7900333550780", "kind": "order"}, "admin")
	if err != nil || str(old, "status") != "ready" {
		t.Fatal(old, err)
	}
	oldDoc := old["document"].(Record)
	prepared, err := s.PreparePrint(ctx, str(old, "id"), Record{"request_id": "already-prepared", "transport": "mock"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveClientPricing(ctx, oid, cid, ClientPricingRequest{Items: []ItemPricingChoice{pricingChoice(items[0], true)}}, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.PreparePrint(ctx, str(old, "id"), Record{"request_id": "stale-after-save", "transport": "mock"}, "admin"); err == nil || !strings.Contains(err.Error(), "Valores") {
		t.Fatal("stale full order printed", err)
	}
	retry, err := s.PreparePrint(ctx, str(old, "id"), Record{"request_id": "already-prepared", "transport": "mock"}, "admin")
	if err != nil || cents(retry["document"].(Record), "total_sale_price_cents") != cents(prepared["document"].(Record), "total_sale_price_cents") {
		t.Fatal("historical attempt mutated", err)
	}
	fresh, err := s.PrintingLookup(ctx, Record{"request_id": "fresh-csv-pricing", "ean": "7900333550780", "kind": "order"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	doc := fresh["document"].(Record)
	exported, err := s.ClientOrderDocument(ctx, oid, cid, nil)
	if err != nil || cents(doc, "total_sale_price_cents") != 131170 || cents(doc, "total_sale_price_cents") != cents(exported, "total_sale_price_cents") || cents(oldDoc, "total_sale_price_cents") != 2600 {
		t.Fatal(doc, exported, err)
	}
	pub, err := s.PublicOrder(ctx, strings.TrimPrefix(str(doc, "qr_content"), s.SiteURL+"/pedido-publico/"))
	b, _ := json.Marshal(pub)
	if err != nil || strings.Contains(string(b), "sale_price_cents") || strings.Contains(string(b), "value_cents") {
		t.Fatal("public financial data leaked", string(b), err)
	}
	if str(fresh, "order_id") != oid || str(fresh, "client_id") != cid {
		t.Fatal("refresh identity missing", fresh)
	}
}

func TestClientPricingRoutesValidateJSONAndServeDocuments(t *testing.T) {
	ctx := context.Background()
	s, _, oid, _, items := editableFixture(t)
	cid := str(items[0], "client_id")
	path := "/orders-manual/" + oid + "/clients/" + cid + "/pricing"
	for _, body := range []string{`{"items":[],"extra":1}`, `{"items":[{"id":"x","use_csv_price":"true"}]}`, `{"items":[]} {}`} {
		res := Serve(ctx, s, events.APIGatewayProxyRequest{HTTPMethod: "PATCH", Path: path, Body: body}, "admin")
		if res.StatusCode != 400 {
			t.Fatal(res)
		}
	}
	body, _ := json.Marshal(ClientPricingRequest{Items: []ItemPricingChoice{pricingChoice(items[0], true)}})
	res := Serve(ctx, s, events.APIGatewayProxyRequest{HTTPMethod: "PATCH", Path: path, Body: string(body)}, "admin")
	if res.StatusCode != 200 {
		t.Fatal(res)
	}
	for _, path := range []string{fmt.Sprintf("/orders-manual/clients/%s/order-options", cid), fmt.Sprintf("/orders-manual/%s/clients/%s/document", oid, cid)} {
		res := Serve(ctx, s, events.APIGatewayProxyRequest{HTTPMethod: "GET", Path: path}, "admin")
		if res.StatusCode != 200 {
			t.Fatal(res)
		}
	}
}
