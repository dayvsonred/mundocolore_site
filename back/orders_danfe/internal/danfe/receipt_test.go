package danfe

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestOrderReceiptHasPerProductEANAndSalePricesButPublicQRHasNoPrices(t *testing.T) {
	ctx := context.Background()
	s, db, collection := setup(t)
	s.Logs, s.SiteURL = "logs", "https://mundocolorestore.com"
	db.data["products|COLLECTION#"+collection+"|"]["spread_default_percent"] = 25
	o, err := s.CreateOrder(ctx, "Pedido completo", collection, "admin")
	if err != nil {
		t.Fatal(err)
	}
	oid, key := str(o, "id"), strings.Repeat("1", 44)
	xml := string(pricingXML(key, "38.00"))
	xml = strings.ReplaceAll(xml, "1404.47107.P.000106", "1404.4545.P.001245")
	xml = strings.ReplaceAll(xml, "7900333550780", "7900333644762")
	xml = strings.Replace(xml, "</infNFe>", `<det nItem="2"><prod><cProd>1404.4546.M.000106</cProd><cEAN>7900333550780</cEAN><xProd>Segundo produto</xProd><qCom>1</qCom><vUnCom>20.00</vUnCom></prod></det></infNFe>`, 1)
	if _, err = s.ImportXML(ctx, fileRequest([]byte(xml), collection, oid), "admin"); err != nil {
		t.Fatal(err)
	}
	csv := "COD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE\n4545;1245;P;999;Maria\n4545;1245;P;999;Maria\n4546;106;M;999;Maria\n9999;999;G;0;Maria\n4545;1245;P;999;Joana\n"
	if _, err = s.ImportCSV(ctx, fileRequest([]byte(csv), collection, oid), "admin"); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Detail(ctx, "orders-manual", oid, nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	cid := ""
	for _, r := range rows["items"].([]Record) {
		if str(r, "client_name") == "MARIA" {
			cid = str(r, "client_id")
			break
		}
	}
	v, err := s.PrintingLookup(ctx, Record{"request_id": "priced-receipt", "ean": "7900333644762", "kind": "order"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.SelectPrinting(ctx, str(v, "id"), Record{"order_id": oid, "client_id": cid}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	assertReceipt := func(doc Record, total int64, firstPrice, secondPrice int64) {
		t.Helper()
		items := records(doc["items"])
		if len(items) != 4 || cents(doc, "total_sale_price_cents") != total {
			t.Fatal("incorrect receipt total or customer units", doc)
		}
		count := 0
		for _, item := range items {
			switch str(item, "code") {
			case "4545":
				if str(item, "barcode") != "7900333644762" || cents(item, "sale_price_cents") != firstPrice {
					t.Fatal(item)
				}
				count++
			case "4546":
				if str(item, "barcode") != "7900333550780" || cents(item, "sale_price_cents") != secondPrice {
					t.Fatal(item)
				}
			case "9999":
				if str(item, "barcode") != "" || cents(item, "sale_price_cents") != 0 {
					t.Fatal(item)
				}
			default:
				t.Fatal("unexpected item", item)
			}
		}
		if count != 2 {
			t.Fatal("repeated units were lost")
		}
	}
	doc := v["document"].(Record)
	assertReceipt(doc, 12000, 4750, 2500)
	encoded, _ := json.Marshal(doc)
	for _, field := range []string{"cost_price_cents", "value_cents", "spread_percent", "vUnCom"} {
		if strings.Contains(string(encoded), `"`+field+`"`) {
			t.Fatal("receipt exposed a non-sale value", field)
		}
	}
	// Receipt amounts are frozen with the verification, so a reprint agrees with
	// its preview even if the invoice spread changes afterwards.
	percent := 50.0
	if _, err = s.UpdateInvoiceSpread(ctx, key, &percent, "admin"); err != nil {
		t.Fatal(err)
	}
	p, err := s.PreparePrint(ctx, str(v, "id"), Record{"request_id": "priced-print", "transport": "windows"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	assertReceipt(p["document"].(Record), 12000, 4750, 2500)
	if _, err = s.FinishPrint(ctx, str(p, "print_id"), Record{"status": "sent_spooler", "printed_at": now()}, "admin"); err != nil {
		t.Fatal(err)
	}
	rows, err = s.Detail(ctx, "orders-manual", oid, nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range rows["items"].([]Record) {
		if item["bipado"] == true {
			t.Fatal("full receipt checked an ordered unit")
		}
	}
	token := strings.TrimPrefix(str(doc, "qr_content"), s.SiteURL+"/pedido-publico/")
	publicDoc, err := s.PublicOrder(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ = json.Marshal(publicDoc)
	for _, field := range []string{"sale_price_cents", "total_sale_price_cents", "cost_price_cents", "value_cents", "spread_percent"} {
		if strings.Contains(string(encoded), `"`+field+`"`) {
			t.Fatal("QR public view exposed financial data", field)
		}
	}
	// Snapshots created before the update can still supply the correct values.
	// The verification response omits storage keys; retrieve its snapshot id.
	verification, _ := db.Get(ctx, s.Logs, "VERIFY#"+str(v, "id"), "META")
	for _, r := range db.data {
		if str(r, "pk") == "SNAPSHOT#"+str(verification, "snapshot_id") && str(r, "entity_type") == "snapshot_item" {
			delete(r, "sale_price_cents")
			delete(r, "barcode")
		}
	}
	legacy, err := s.verificationResponse(ctx, verification)
	if err != nil {
		t.Fatal(err)
	}
	assertReceipt(legacy["document"].(Record), 14400, 5700, 3000)
}
