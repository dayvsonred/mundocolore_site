package danfe

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
)

func checkedReceiptFixture(t *testing.T, count int) (Service, *memoryStore, string, string, string, string) {
	t.Helper()
	ctx := context.Background()
	s, db, k := setup(t)
	s.Logs = "logs"
	s.SiteURL = "https://mundocolorestore.com"
	o, err := s.CreateOrder(ctx, "Pedido", k, "admin")
	if err != nil {
		t.Fatal(err)
	}
	oid := str(o, "id")
	key := strings.Repeat("2", 44)
	if _, err = s.ImportXML(ctx, fileRequest(pricingXML(key, "10.00"), k, oid), "admin"); err != nil {
		t.Fatal(err)
	}
	csv := "COD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE\n" + strings.Repeat("47107;106;P;999;Maria\n", count) + "47107;106;P;999;Joana\n"
	if _, err = s.ImportCSV(ctx, fileRequest([]byte(csv), k, oid), "admin"); err != nil {
		t.Fatal(err)
	}
	d, err := s.Detail(ctx, "orders-manual", oid, nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	cid := ""
	for _, r := range d["items"].([]Record) {
		if str(r, "client_name") == "MARIA" {
			cid = str(r, "client_id")
			break
		}
	}
	v, err := s.PrintingLookup(ctx, Record{"request_id": "initial", "ean": "7900333550780", "kind": "order"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.SelectPrinting(ctx, str(v, "id"), Record{"order_id": oid, "client_id": cid}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	return s, db, oid, cid, str(v, "id"), key
}

func TestCheckedReceiptsLatestLimitsFreezeAndNeverMarkPieces(t *testing.T) {
	ctx := context.Background()
	s, db, oid, cid, vid, _ := checkedReceiptFixture(t, 112)
	rows, err := s.clientOrderRows(ctx, oid, cid)
	if err != nil {
		t.Fatal(err)
	}
	for n, r := range rows {
		r["bipado"] = n < 110
		r["bipado_received_at"] = time.Date(2026, 12, 5, 12, 0, n, 0, time.UTC).Format(time.RFC3339Nano)
		if err = db.Put(ctx, s.Orders, r, false); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		mode  string
		limit interface{}
		count int
	}{{"all", nil, 112}, {"checked", nil, 110}, {"latest", nil, 110}, {"latest", float64(500), 110}, {"latest", float64(5), 5}} {
		in := Record{"request_id": fmt.Sprint(tc.mode, tc.limit), "mode": tc.mode}
		if tc.limit != nil {
			in["limit"] = tc.limit
		}
		v, e := s.CreateReceipt(ctx, vid, in, "admin")
		if e != nil {
			t.Fatal(e)
		}
		doc := v["document"].(Record)
		items := records(doc["items"])
		if len(items) != tc.count || cents(doc, "total_sale_price_cents") != int64(tc.count*1000) {
			t.Fatal("wrong selected items or total", doc)
		}
		if tc.mode == "latest" {
			if str(items[0], "id") != str(rows[109], "id") {
				t.Fatal("newest confirmation not first", items[0])
			}
		}
		// New bipagem and an uncheck after selection must not change receipt membership.
		change := rows[109]
		change["bipado"] = false
		db.Put(ctx, s.Orders, change, false)
		p, e := s.PreparePrint(ctx, str(v, "id"), Record{"request_id": "print-" + str(v, "id"), "transport": "windows"}, "admin")
		if e != nil {
			t.Fatal(e)
		}
		if len(records(p["document"].(Record)["items"])) != tc.count {
			t.Fatal("selection changed at prepare")
		}
		if _, e = s.FinishPrint(ctx, str(p, "print_id"), Record{"status": "sent_spooler", "printed_at": now()}, "admin"); e != nil {
			t.Fatal(e)
		}
		stored, _ := db.Get(ctx, s.Orders, str(change, "pk"), str(change, "sk"))
		if stored["bipado"] == true || str(stored, "reservation_id") != "" {
			t.Fatal("receipt modified bipagem")
		}
		change["bipado"] = true
		db.Put(ctx, s.Orders, change, false)
		retry, e := s.CreateReceipt(ctx, vid, in, "admin")
		if e != nil || str(retry, "id") != str(v, "id") {
			t.Fatal("receipt retry not idempotent", e)
		}
	}
	if _, err = s.CreateReceipt(ctx, vid, Record{"request_id": "all<nil>", "mode": "latest"}, "admin"); err == nil {
		t.Fatal("request reuse with different selection accepted")
	}
}

func TestReceiptDefaultsAndPerCustomerOrderInstallments(t *testing.T) {
	ctx := context.Background()
	s, _, oid, cid, vid, key := checkedReceiptFixture(t, 2)
	get := func(request string) Record {
		t.Helper()
		v, e := s.CreateReceipt(ctx, vid, Record{"request_id": request, "mode": "all"}, "admin")
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	v := get("default")
	if cents(v["document"].(Record), "installments") != 3 {
		t.Fatal(v)
	}
	if _, e := s.UpdateInvoiceInstallments(ctx, key, Record{"installments": float64(5)}, "admin"); e != nil {
		t.Fatal(e)
	}
	v = get("invoice-default")
	if cents(v["document"].(Record), "installments") != 5 {
		t.Fatal(v)
	}
	v, e := s.UpdatePrintingInstallments(ctx, str(v, "id"), Record{"installments": float64(2)}, "admin")
	if e != nil {
		t.Fatal(e)
	}
	if cents(v["document"].(Record), "installments") != 2 {
		t.Fatal(v)
	}
	if _, e = s.UpdateInvoiceInstallments(ctx, key, Record{"installments": float64(6)}, "admin"); e != nil {
		t.Fatal(e)
	}
	v = get("customer-override")
	if cents(v["document"].(Record), "installments") != 2 {
		t.Fatal("invoice overwrote customer override")
	}
	page, e := s.ClientOrders(ctx, cid, nil, 100)
	if e != nil {
		t.Fatal(e)
	}
	for _, item := range page["items"].([]Record) {
		if cents(item, "installments") != 2 {
			t.Fatal(item)
		}
	}
	if _, e = s.SaveReceiptSettings(ctx, oid, cid, Record{"installments": float64(4)}, "admin"); e != nil {
		t.Fatal(e)
	}
	v = get("site-override")
	if cents(v["document"].(Record), "installments") != 4 {
		t.Fatal(v)
	}
	// Another customer in the same order keeps inheriting the XML default.
	rows, _ := all(ctx, s.DB, s.Orders, "", "ORDER#"+oid, "ITEM#")
	for _, item := range rows {
		if str(item, "client_id") != cid {
			n, e := s.receiptInstallments(ctx, oid, str(item, "client_id"), rows)
			if e != nil || n != 6 {
				t.Fatal(n, e)
			}
			break
		}
	}
	token := strings.TrimPrefix(str(v["document"].(Record), "qr_content"), s.SiteURL+"/pedido-publico/")
	pub, e := s.PublicOrder(ctx, token)
	if e != nil {
		t.Fatal(e)
	}
	encoded, _ := json.Marshal(pub)
	for _, field := range []string{"installments", "sale_price_cents", "total_sale_price_cents"} {
		if strings.Contains(string(encoded), `"`+field+`"`) {
			t.Fatal("financial field leaked to public QR", field)
		}
	}
}

func TestReceiptInvalidInputsEmptyCheckedAndOwnership(t *testing.T) {
	ctx := context.Background()
	s, _, oid, cid, vid, key := checkedReceiptFixture(t, 2)
	if _, e := s.CreateReceipt(ctx, vid, Record{"request_id": "empty", "mode": "checked"}, "admin"); e == nil || !strings.Contains(e.Error(), "nenhuma peça") {
		t.Fatal("empty checked receipt allowed", e)
	}
	for _, value := range []interface{}{float64(0), float64(-1), float64(1.5), "5", true} {
		if _, e := s.CreateReceipt(ctx, vid, Record{"request_id": "bad", "mode": "latest", "limit": value}, "admin"); e == nil {
			t.Fatal("invalid limit", value)
		}
		if _, e := s.UpdateInvoiceInstallments(ctx, key, Record{"installments": value}, "admin"); e == nil {
			t.Fatal("invalid installments", value)
		}
		if _, e := s.UpdatePrintingInstallments(ctx, vid, Record{"installments": value}, "admin"); e == nil {
			t.Fatal("invalid app installments", value)
		}
	}
	if _, e := s.CreateReceipt(ctx, vid, Record{"request_id": "other", "mode": "all"}, "other-user"); e == nil {
		t.Fatal("other user's selection accepted")
	}
	if _, e := s.UpdatePrintingInstallments(ctx, vid, Record{"installments": float64(2)}, "other-user"); e == nil {
		t.Fatal("other user's parcelamento accepted")
	}
	if _, e := s.SaveReceiptSettings(ctx, oid, "non-customer", Record{"installments": float64(2)}, "admin"); e == nil {
		t.Fatal("unrelated customer accepted")
	}
	if _, e := s.SaveReceiptSettings(ctx, "other-order", cid, Record{"installments": float64(2)}, "admin"); e == nil {
		t.Fatal("unrelated order accepted")
	}
}

func TestLatestCheckedUsesServerTimeAndStableTieBreak(t *testing.T) {
	rows := []Record{
		{"id": "a", "client_id": "c", "bipado": true, "bipado_received_at": "2026-12-05T12:00:00Z", "bipado_at": "2027-01-01T00:00:00Z"},
		{"id": "b", "client_id": "c", "bipado": true, "bipado_received_at": "2026-12-05T12:00:00.100Z"},
		{"id": "c", "client_id": "c", "bipado": true, "bipado_received_at": "2026-12-05T09:00:00.100-03:00"},
		{"id": "z", "client_id": "other", "bipado": true, "bipado_received_at": "2027-01-01T00:00:00Z"},
		{"id": "x", "client_id": "c", "bipado": false, "bipado_received_at": "2027-01-01T00:00:00Z"},
	}
	latest := receiptRows(rows, "c", "latest", 2)
	if len(latest) != 2 || str(latest[0], "id") != "c" || str(latest[1], "id") != "b" {
		t.Fatal(latest)
	}
}

func TestReceiptAndInstallmentRoutes(t *testing.T) {
	ctx := context.Background()
	s, _, oid, cid, vid, key := checkedReceiptFixture(t, 2)
	for _, request := range []events.APIGatewayProxyRequest{
		{HTTPMethod: "PATCH", Path: "/danfe/" + key + "/installments", Body: `{"installments":5}`},
		{HTTPMethod: "PATCH", Path: "/orders-manual/" + oid + "/clients/" + cid + "/receipt-settings", Body: `{"installments":2}`},
		{HTTPMethod: "PATCH", Path: "/printing/verifications/" + vid + "/installments", Body: `{"installments":4}`},
		{HTTPMethod: "POST", Path: "/printing/verifications/" + vid + "/receipts", Body: `{"request_id":"route-test","mode":"all"}`},
	} {
		r := Serve(ctx, s, request, "admin")
		if r.StatusCode != 200 {
			t.Fatal(request.Path, r)
		}
	}
	r := Serve(ctx, s, events.APIGatewayProxyRequest{HTTPMethod: "POST", Path: "/printing/verifications/" + vid + "/receipts", Body: `{"request_id":"anonymous","mode":"all"}`}, "")
	if r.StatusCode != 401 {
		t.Fatal("anonymous receipt allowed", r)
	}
}
