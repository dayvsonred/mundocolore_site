package danfe

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

func printFixture(t *testing.T) (Service, string, string, string) {
	t.Helper()
	ctx := context.Background()
	s, _, k := setup(t)
	s.Logs = "logs"
	s.SiteURL = "https://mundocolorestore.com"
	o, e := s.CreateOrder(ctx, "Pedido de teste", k, "admin")
	if e != nil {
		t.Fatal(e)
	}
	oid := str(o, "id")
	_, e = s.ImportCSV(ctx, fileRequest([]byte("CÓD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE\n47107;106;P;39,90;Maria\n47107;106;P;39,90;Maria\n47107;106;P;39,90;Joana\n"), k, oid), "admin")
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.ImportXML(ctx, fileRequest(example(t, "42261182663337000143550010015716971003143397-procNFe.xml"), k, oid), "admin")
	if e != nil {
		t.Fatal(e)
	}
	d, e := s.Detail(ctx, "orders-manual", oid, nil, 100)
	if e != nil {
		t.Fatal(e)
	}
	maria := ""
	joana := ""
	for _, r := range d["items"].([]Record) {
		cid := str(r, "client_id")
		_, e = s.SaveCustomer(ctx, cid, Record{"neighborhood": "CENTRO"}, "admin")
		if e != nil {
			t.Fatal(e)
		}
		if str(r, "client_name") == "MARIA" {
			maria = cid
		} else {
			joana = cid
		}
	}
	return s, oid, maria, joana
}
func TestPrintingChecksOneUnitAndPublicViewHasNoPrices(t *testing.T) {
	ctx := context.Background()
	s, oid, cid, _ := printFixture(t)
	in := Record{"request_id": "scan-1", "ean": "7900333550780", "kind": "label"}
	v, e := s.PrintingLookup(ctx, in, "admin")
	if e != nil {
		t.Fatal(e)
	}
	if str(v, "status") != "needs_selection" || len(records(v["candidates"])) != 2 {
		t.Fatal(v)
	}
	vid := str(v, "id")
	again, e := s.PrintingLookup(ctx, in, "admin")
	if e != nil || str(again, "verification_id") != str(v, "verification_id") {
		t.Fatal("lookup retry duplicated verification", e)
	}
	v, e = s.SelectPrinting(ctx, vid, Record{"order_id": oid, "client_id": cid}, "admin")
	if e != nil {
		t.Fatal(e)
	}
	doc := v["document"].(Record)
	if len(records(doc["items"])) != 2 {
		t.Fatal(doc)
	}
	b, _ := json.Marshal(doc)
	for _, field := range []string{"value_cents", "price", "cost_price_cents", "sale_price_cents", "spread_percent", "vUnCom", "vProd", "phone", "street"} {
		if strings.Contains(string(b), `"`+field+`"`) {
			t.Fatal("private field leaked", field)
		}
	}
	token := strings.TrimPrefix(str(doc, "qr_content"), s.SiteURL+"/pedido-publico/")
	mock, e := s.PreparePrint(ctx, vid, Record{"request_id": "mock-1", "transport": "mock"}, "admin")
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.FinishPrint(ctx, str(mock, "print_id"), Record{"status": "simulated", "printed_at": now()}, "admin")
	if e != nil {
		t.Fatal(e)
	}
	pub, e := s.PublicOrder(ctx, token)
	if e != nil || pub["checked_count"] != 0 {
		t.Fatal(pub, e)
	}
	p1, e := s.PreparePrint(ctx, vid, Record{"request_id": "real-1", "transport": "windows"}, "admin")
	if e != nil {
		t.Fatal(e)
	}
	p2, e := s.PreparePrint(ctx, vid, Record{"request_id": "real-2", "transport": "windows"}, "admin")
	if e != nil {
		t.Fatal(e)
	}
	if str(p1["document"].(Record), "item_id") == str(p2["document"].(Record), "item_id") {
		t.Fatal("same unit reserved twice")
	}
	if _, e = s.PreparePrint(ctx, vid, Record{"request_id": "real-3", "transport": "windows"}, "admin"); e == nil {
		t.Fatal("overbooked units")
	}
	pid := str(p1, "print_id")
	printed := now()
	result := Record{"status": "sent_spooler", "printed_at": printed, "spooler_id": "123"}
	if _, e = s.FinishPrint(ctx, pid, result, "admin"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.FinishPrint(ctx, pid, result, "admin"); e != nil {
		t.Fatal("confirmation not idempotent", e)
	}
	pub, e = s.PublicOrder(ctx, token)
	if e != nil || pub["checked_count"] != 1 {
		t.Fatal(pub, e)
	}
	_, e = s.FinishPrint(ctx, str(p2, "print_id"), Record{"status": "uncertain", "printed_at": now()}, "admin")
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.FinishPrint(ctx, str(p2, "print_id"), Record{"status": "failed", "printed_at": now(), "resolution_reason": "Conferido no equipamento"}, "other-admin")
	if e != nil {
		t.Fatal(e)
	}
	itemID := str(p1["document"].(Record), "item_id")
	reprint, e := s.PreparePrint(ctx, vid, Record{"request_id": "repeat-1", "transport": "windows", "reprint": true, "item_id": itemID}, "admin")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.FinishPrint(ctx, str(reprint, "print_id"), Record{"status": "sent_spooler", "printed_at": now()}, "admin"); e != nil {
		t.Fatal(e)
	}
	pub, e = s.PublicOrder(ctx, token)
	if e != nil || pub["checked_count"] != 1 {
		t.Fatal("reprint checked another unit", e)
	}
	if _, e = s.UncheckItem(ctx, Record{"order_id": oid, "item_id": itemID}, "admin"); e == nil {
		t.Fatal("missing reason accepted")
	}
	if _, e = s.UncheckItem(ctx, Record{"order_id": oid, "item_id": itemID, "reason": "Conferência corrigida"}, "admin"); e != nil {
		t.Fatal(e)
	}
	pub, e = s.PublicOrder(ctx, token)
	if e != nil || pub["checked_count"] != 0 {
		t.Fatal(pub, e)
	}
	if _, e = s.RevokePublic(ctx, vid, "admin"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.PublicOrder(ctx, token); e == nil {
		t.Fatal("revoked QR remained public")
	}
}
func TestOrderReceiptLoadsEveryPageAndNeverChecksItems(t *testing.T) {
	ctx := context.Background()
	s, oid, cid, _ := printFixture(t)
	b := []byte("CÓD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE\n" + strings.Repeat("47107;106;P;0;Maria\n", 205))
	req := fileRequest(b, "", oid)
	req.ClientResolutions = map[string]string{"MARIA": cid}
	if _, e := s.ImportCSV(ctx, req, "admin"); e != nil {
		t.Fatal(e)
	}
	v, e := s.PrintingLookup(ctx, Record{"request_id": "full-order", "ean": "7900333550780", "kind": "order"}, "admin")
	if e != nil {
		t.Fatal(e)
	}
	v, e = s.SelectPrinting(ctx, str(v, "id"), Record{"order_id": oid, "client_id": cid}, "admin")
	if e != nil {
		t.Fatal(e)
	}
	if len(records(v["document"].(Record)["items"])) != 207 {
		t.Fatal("order truncated")
	}
	document := v["document"].(Record)
	var total int64
	for _, item := range records(document["items"]) {
		if _, ok := item["sale_price_cents"]; !ok {
			t.Fatal("missing unit sale price")
		}
		total += cents(item, "sale_price_cents")
	}
	if cents(document, "total_sale_price_cents") != total || total == 0 {
		t.Fatal("total did not include every page", document)
	}
	p, e := s.PreparePrint(ctx, str(v, "id"), Record{"request_id": "full-print", "transport": "windows"}, "admin")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.FinishPrint(ctx, str(p, "print_id"), Record{"status": "sent_spooler", "printed_at": now()}, "admin"); e != nil {
		t.Fatal(e)
	}
	d, e := s.Detail(ctx, "orders-manual", oid, nil, 100)
	if e != nil {
		t.Fatal(e)
	}
	for _, r := range d["items"].([]Record) {
		if r["bipado"] == true {
			t.Fatal("receipt checked products")
		}
	}
}

func TestPrintingAllowsEmptyNeighborhoodAndUpdatesCustomerAndQR(t *testing.T) {
	ctx := context.Background()
	s, oid, cid, _ := printFixture(t)
	if _, e := s.SaveCustomer(ctx, cid, Record{"neighborhood": "", "phone": "123456", "street": "Rua preservada"}, "admin"); e != nil {
		t.Fatal(e)
	}
	v, e := s.PrintingLookup(ctx, Record{"request_id": "empty-neighborhood", "ean": "7900333550780", "kind": "label"}, "admin")
	if e != nil {
		t.Fatal(e)
	}
	vid := str(v, "id")
	v, e = s.SelectPrinting(ctx, vid, Record{"client_id": cid, "order_id": oid}, "admin")
	if e != nil {
		t.Fatal(e)
	}
	doc := v["document"].(Record)
	if str(doc, "neighborhood") != "" || str(doc["product"].(Record), "code") != "47107" {
		t.Fatal(doc)
	}
	// DynamoDB's marshaler can persist empty strings as NULL. The API returns "".
	header, _ := s.DB.Get(ctx, s.Logs, "SNAPSHOT#"+str(doc, "document_id"), "META")
	header["neighborhood"] = nil
	if e = s.DB.Put(ctx, s.Logs, header, false); e != nil {
		t.Fatal(e)
	}
	normalized, er := s.verificationResponse(ctx, mustVerification(t, s, vid))
	if er != nil || normalized["document"].(Record)["neighborhood"] != "" {
		t.Fatal(normalized, er)
	}
	if _, e = s.PreparePrint(ctx, vid, Record{"request_id": "empty-print", "transport": "mock"}, "admin"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.UpdatePrintingNeighborhood(ctx, vid, Record{"neighborhood": "Forbidden"}, "another-admin"); e == nil {
		t.Fatal("another user's verification edited")
	}
	if _, e = s.UpdatePrintingNeighborhood(ctx, vid, Record{"neighborhood": 42}, "admin"); e == nil {
		t.Fatal("invalid neighborhood accepted")
	}
	response := printingRoute(ctx, s, events.APIGatewayProxyRequest{HTTPMethod: "PATCH"}, []string{"printing", "verifications", vid, "neighborhood"}, nil, []byte(`{"neighborhood":"  NOVO BAIRRO  "}`), "admin", 100)
	if response.StatusCode != 200 {
		t.Fatal(response.Body)
	}
	c, _ := s.DB.Get(ctx, s.Customers, "CLIENT#"+cid, "META")
	if str(c, "neighborhood") != "NOVO BAIRRO" || str(c, "phone") != "123456" || str(c, "street") != "Rua preservada" {
		t.Fatal(c)
	}
	token := strings.TrimPrefix(str(doc, "qr_content"), s.SiteURL+"/pedido-publico/")
	pub, e := s.PublicOrder(ctx, token)
	if e != nil || str(pub, "neighborhood") != "NOVO BAIRRO" {
		t.Fatal(pub, e)
	}
	if _, e = s.UpdatePrintingNeighborhood(ctx, vid, Record{"neighborhood": ""}, "admin"); e != nil {
		t.Fatal(e)
	}
}

func TestAllowReprintUsesPendingUnitsBeforeAlreadyCheckedUnits(t *testing.T) {
	ctx := context.Background()
	s, oid, cid, _ := printFixture(t)
	v, e := s.PrintingLookup(ctx, Record{"request_id": "repeat-scan", "ean": "7900333550780", "kind": "label"}, "admin")
	if e != nil {
		t.Fatal(e)
	}
	vid := str(v, "id")
	if _, e = s.SelectPrinting(ctx, vid, Record{"client_id": cid, "order_id": oid}, "admin"); e != nil {
		t.Fatal(e)
	}
	first := ""
	for _, request := range []string{"first-unit", "second-unit"} {
		p, er := s.PreparePrint(ctx, vid, Record{"request_id": request, "transport": "windows", "allow_reprint": true}, "admin")
		if er != nil {
			t.Fatal(er)
		}
		doc := p["document"].(Record)
		if doc["reprint"] == true || str(doc["product"].(Record), "id") != str(doc, "item_id") {
			t.Fatal(doc)
		}
		if first == "" {
			first = str(doc, "item_id")
		} else if first == str(doc, "item_id") {
			t.Fatal("checked unit chosen before pending unit")
		} else {
			if _, er = s.PreparePrint(ctx, vid, Record{"request_id": "while-reserved", "transport": "windows", "allow_reprint": true}, "admin"); er == nil {
				t.Fatal("reprint bypassed a pending reservation")
			}
		}
		if _, er = s.FinishPrint(ctx, str(p, "print_id"), Record{"status": "sent_spooler", "printed_at": now()}, "admin"); er != nil {
			t.Fatal(er)
		}
	}
	if _, e = s.PreparePrint(ctx, vid, Record{"request_id": "without-permission", "transport": "windows"}, "admin"); e == nil {
		t.Fatal("unchecked reprint flag allowed duplicate")
	}
	sk, _ := itemSK(first)
	before, _ := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, sk)
	p, e := s.PreparePrint(ctx, vid, Record{"request_id": "automatic-reprint", "transport": "windows", "allow_reprint": true}, "admin")
	if e != nil {
		t.Fatal(e)
	}
	doc := p["document"].(Record)
	if doc["reprint"] != true || str(doc, "item_id") != first {
		t.Fatal(doc)
	}
	if _, e = s.FinishPrint(ctx, str(p, "print_id"), Record{"status": "sent_spooler", "printed_at": now()}, "admin"); e != nil {
		t.Fatal(e)
	}
	after, _ := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, sk)
	if str(before, "bipado_at") != str(after, "bipado_at") || str(before, "print_id") != str(after, "print_id") {
		t.Fatal("reprint changed original check")
	}
	current, e := s.verificationResponse(ctx, mustVerification(t, s, vid))
	if e != nil || current["document"].(Record)["checked_count"] != 2 {
		t.Fatal(current, e)
	}
}

func mustVerification(t *testing.T, s Service, id string) Record {
	t.Helper()
	v, e := s.DB.Get(context.Background(), s.Logs, "VERIFY#"+id, "META")
	if e != nil {
		t.Fatal(e)
	}
	return v
}

func TestLabelProductUsesTheScannedItemRatherThanFirstOrderItem(t *testing.T) {
	doc := Record{"kind": "label", "items": []Record{{"id": "other", "code": "111", "size": "G", "color": "1"}, {"id": "scanned", "code": "47347", "size": "1", "color": "156114"}}}
	addLabelProduct(doc, Record{"matched_item_ids": []string{"scanned"}}, "")
	if str(doc["product"].(Record), "code") != "47347" {
		t.Fatal(doc)
	}
}
