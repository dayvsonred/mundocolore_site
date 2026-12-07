package danfe

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

func pricingXML(key, cost string) []byte {
	price := ""
	if cost != "" {
		price = "<vUnCom>" + cost + "</vUnCom>"
	}
	return []byte(`<NFe xmlns="http://www.portalfiscal.inf.br/nfe"><infNFe Id="NFe` + key + `" versao="4.00"><ide><nNF>1</nNF></ide><det nItem="1"><prod><cProd>1404.47107.P.000106</cProd><cEAN>7900333550780</cEAN><xProd>Produto de teste</xProd><qCom>3</qCom>` + price + `<vProd>254.70</vProd></prod></det></infNFe></NFe>`)
}

func assertPrices(t *testing.T, item Record, cost, sale int64, source string) {
	t.Helper()
	if cents(item, "cost_price_cents") != cost || cents(item, "sale_price_cents") != sale || str(item, "price_source") != source {
		t.Fatalf("expected cost=%d sale=%d source=%s, got %+v", cost, sale, source, item)
	}
}

func TestXMLPricePrecisionAndSaleRounding(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		cents int64
	}{{"84.90", 8490}, {"84.9000000000", 8490}, {"84.905", 8491}, {"0", 0}, {"", 0}, {"0.0049999999", 0}, {"0.0050000000", 1}} {
		got, err := xmlCost(tc.raw)
		if err != nil || got != tc.cents {
			t.Fatalf("%q: %d %v", tc.raw, got, err)
		}
	}
	for _, raw := range []string{"-1", "NaN", "84,90", "abc", "1.12345678901", "1000000001"} {
		if _, err := xmlCost(raw); err == nil {
			t.Fatalf("invalid XML cost accepted: %q", raw)
		}
	}
	assertPrices(t, priceFields(8490, 3000, "danfe_xml"), 8490, 11037, "danfe_xml")
	assertPrices(t, priceFields(8490, 1250, "danfe_xml"), 8490, 9551, "danfe_xml")
	assertPrices(t, priceFields(1, 5000, "danfe_xml"), 1, 2, "danfe_xml")
}

func TestXMLCostWinsInBothImportOrdersAndCustomerViews(t *testing.T) {
	for _, xmlFirst := range []bool{true, false} {
		t.Run(fmt.Sprint(xmlFirst), func(t *testing.T) {
			ctx := context.Background()
			s, db, collection := setup(t)
			db.data["products|COLLECTION#"+collection+"|"]["spread_default_percent"] = 30.0
			order, err := s.CreateOrder(ctx, "Pedido", collection, "admin")
			if err != nil {
				t.Fatal(err)
			}
			oid, key := str(order, "id"), strings.Repeat("1", 44)
			csv := fileRequest([]byte("COD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE\n47107;106;P;999,00;Maria\n"), collection, oid)
			xml := fileRequest(pricingXML(key, "84.90"), collection, oid)
			importXML := func() {
				t.Helper()
				if _, e := s.ImportXML(ctx, xml, "admin"); e != nil {
					t.Fatal(e)
				}
			}
			if xmlFirst {
				importXML()
			}
			preview := csv
			preview.DryRun = true
			p, err := s.ImportCSV(ctx, preview, "admin")
			if err != nil {
				t.Fatal(err)
			}
			line := p["preview"].(CSVPreview).Rows[0]
			if xmlFirst && (line.CostPriceCents != 8490 || line.SalePriceCents != 11037) {
				t.Fatal(line)
			}
			if _, err = s.ImportCSV(ctx, csv, "admin"); err != nil {
				t.Fatal(err)
			}
			if !xmlFirst {
				importXML()
			}
			detail, err := s.Detail(ctx, "orders-manual", oid, nil, 100)
			if err != nil {
				t.Fatal(err)
			}
			item := detail["items"].([]Record)[0]
			assertPrices(t, item, 8490, 11037, "danfe_xml")
			if xmlFirst {
				for _, stored := range db.data {
					if str(stored, "entity_type") == "manual_item" {
						assertPrices(t, stored, 8490, 11037, "danfe_xml")
					}
				}
			}
			if cents(item, "value_cents") != 99900 {
				t.Fatal("original CSV value changed")
			}
			customer, err := s.ClientOrders(ctx, str(item, "client_id"), nil, 100)
			if err != nil {
				t.Fatal(err)
			}
			assertPrices(t, customer["items"].([]Record)[0], 8490, 11037, "danfe_xml")
			lookup, err := s.LookupEAN(ctx, "7900333550780", nil)
			if err != nil {
				t.Fatal(err)
			}
			assertPrices(t, lookup["products"].([]Record)[0], 8490, 11037, "danfe_xml")
			assertPrices(t, lookup["clients"].([]Record)[0]["items"].([]Record)[0], 8490, 11037, "danfe_xml")
			// Even an intentional reimport with another CSV value cannot override XML.
			csv.ImportNonce = "second-purchase"
			csv.ClientResolutions = map[string]string{"MARIA": str(item, "client_id")}
			if _, err = s.ImportCSV(ctx, csv, "admin"); err != nil {
				t.Fatal(err)
			}
			detail, err = s.Detail(ctx, "orders-manual", oid, nil, 100)
			if err != nil {
				t.Fatal(err)
			}
			if len(detail["items"].([]Record)) != 2 {
				t.Fatal(detail)
			}
			for _, i := range detail["items"].([]Record) {
				assertPrices(t, i, 8490, 11037, "danfe_xml")
			}
		})
	}
}

func TestMissingXMLCostCSVFallbackAndExplicitXMLZero(t *testing.T) {
	for _, tc := range []struct {
		xml, csv   string
		cost, sale int64
		source     string
	}{
		{"", "12,00", 1200, 1500, "csv"}, {"", "", 0, 0, "none"}, {"0.0000000000", "99,00", 0, 0, "danfe_xml"},
	} {
		t.Run(tc.xml+"/"+tc.csv, func(t *testing.T) {
			ctx := context.Background()
			s, db, k := setup(t)
			db.data["products|COLLECTION#"+k+"|"]["spread_default_percent"] = 25
			o, err := s.CreateOrder(ctx, "Pedido", k, "admin")
			if err != nil {
				t.Fatal(err)
			}
			oid := str(o, "id")
			if _, err = s.ImportXML(ctx, fileRequest(pricingXML(strings.Repeat("2", 44), tc.xml), k, oid), "admin"); err != nil {
				t.Fatal(err)
			}
			header, row := "COD ROUPA;COD COR;TAMANHO;CLIENTE\n", "47107;106;P;Maria\n"
			if tc.csv != "" {
				header = "COD ROUPA;COD COR;TAMANHO;CLIENTE;VALOR\n"
				row = "47107;106;P;Maria;" + tc.csv + "\n"
			}
			if _, err = s.ImportCSV(ctx, fileRequest([]byte(header+row), k, oid), "admin"); err != nil {
				t.Fatal(err)
			}
			detail, err := s.Detail(ctx, "orders-manual", oid, nil, 100)
			if err != nil {
				t.Fatal(err)
			}
			assertPrices(t, detail["items"].([]Record)[0], tc.cost, tc.sale, tc.source)
			// The note's spread also applies when its cost comes from CSV fallback.
			spread := 50.0
			if _, err = s.UpdateInvoiceSpread(ctx, strings.Repeat("2", 44), &spread, "admin"); err != nil {
				t.Fatal(err)
			}
			detail, err = s.Detail(ctx, "orders-manual", oid, nil, 100)
			if err != nil {
				t.Fatal(err)
			}
			assertPrices(t, detail["items"].([]Record)[0], tc.cost, tc.cost*3/2, tc.source)
		})
	}
}

func TestInvoiceSpreadUpdateIsScopedAndRepricesEveryPageWithoutChangingUnits(t *testing.T) {
	ctx := context.Background()
	s, db, k := setup(t)
	db.data["products|COLLECTION#"+k+"|"]["spread_default_percent"] = 30
	orders, keys := []string{}, []string{strings.Repeat("3", 44), strings.Repeat("4", 44)}
	for n, key := range keys {
		o, err := s.CreateOrder(ctx, fmt.Sprint("Pedido", n), k, "admin")
		if err != nil {
			t.Fatal(err)
		}
		oid := str(o, "id")
		orders = append(orders, oid)
		if _, err = s.ImportXML(ctx, fileRequest(pricingXML(key, "84.90"), k, oid), "admin"); err != nil {
			t.Fatal(err)
		}
		csv := "COD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE\n" + strings.Repeat("47107;106;P;999;Maria\n", 105)
		req := fileRequest([]byte(csv), k, oid)
		req.ClientResolutions = map[string]string{"MARIA": "new"}
		if _, err = s.ImportCSV(ctx, req, "admin"); err != nil {
			t.Fatal(err)
		}
	}
	// Preserve a preexisting physical-unit state and compare the entire order table.
	before := map[string]string{}
	for key, r := range db.data {
		if strings.HasPrefix(key, "orders|") {
			r["bipado"] = true
			before[key] = fmt.Sprint(r)
		}
	}
	writes := db.writes
	percent := 50.0
	updated, err := s.UpdateInvoiceSpread(ctx, keys[0], &percent, "admin-2")
	if err != nil || updated["spread_percent"] != 50.0 || str(updated, "spread_updated_by") != "admin-2" {
		t.Fatal(updated, err)
	}
	if db.writes != writes+1 {
		t.Fatal("spread update rewrote items")
	}
	for key, old := range before {
		if fmt.Sprint(db.data[key]) != old {
			t.Fatal("unit state changed")
		}
	}
	for n, oid := range orders {
		cursor := ""
		count := 0
		for {
			detail, e := s.Detail(ctx, "orders-manual", oid, map[string]string{"cursor": cursor}, 100)
			if e != nil {
				t.Fatal(e)
			}
			for _, item := range detail["items"].([]Record) {
				sale := int64(12735)
				if n == 1 {
					sale = 11037
				}
				assertPrices(t, item, 8490, sale, "danfe_xml")
				assertPrices(t, item["invoices"].([]Record)[0], 8490, sale, "danfe_xml")
				count++
			}
			cursor = str(detail, "next_cursor")
			if cursor == "" {
				break
			}
		}
		if count != 105 {
			t.Fatal(count)
		}
	}
	invoice, err := s.Detail(ctx, "danfe", keys[0], nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	assertPrices(t, invoice["items"].([]Record)[0], 8490, 12735, "danfe_xml")
	// Empty payload copies the current collection setting to this note alone.
	db.data["products|COLLECTION#"+k+"|"]["spread_default_percent"] = 12.5
	r := Serve(ctx, s, events.APIGatewayProxyRequest{HTTPMethod: "POST", Path: "/danfe/" + keys[0] + "/spread", Body: `{}`}, "admin")
	if r.StatusCode != 200 {
		t.Fatal(r)
	}
	invoice, err = s.Detail(ctx, "danfe", keys[0], nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	assertPrices(t, invoice["items"].([]Record)[0], 8490, 9551, "danfe_xml")
	for _, body := range []string{`{"spread_percent":-1}`, `{"spread_percent":1.234}`, `{"spread_percent":10001}`, `{"spread_percent":"30"}`, `bad`} {
		r = Serve(ctx, s, events.APIGatewayProxyRequest{HTTPMethod: "POST", Path: "/danfe/" + keys[0] + "/spread", Body: body}, "admin")
		if r.StatusCode != 400 {
			t.Fatal(body, r)
		}
	}
	zero := 0.0
	if _, err = s.UpdateInvoiceSpread(ctx, keys[0], &zero, "admin"); err != nil {
		t.Fatal(err)
	}
	invoice, err = s.Detail(ctx, "danfe", keys[0], nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	assertPrices(t, invoice["items"].([]Record)[0], 8490, 8490, "danfe_xml")
}

func TestLegacyInvoicePricesUseCollectionWithoutMigration(t *testing.T) {
	ctx := context.Background()
	s, db, k := setup(t)
	db.data["products|COLLECTION#"+k+"|"]["spread_default_percent"] = 30
	key := strings.Repeat("5", 44)
	if _, err := s.ImportXML(ctx, fileRequest(pricingXML(key, "84.9000000000"), k, ""), "admin"); err != nil {
		t.Fatal(err)
	}
	for recordKey, r := range db.data {
		if strings.HasPrefix(recordKey, "nfe|") {
			for _, field := range []string{"cost_price_cents", "sale_price_cents", "spread_percent", "price_source"} {
				delete(r, field)
			}
		}
	}
	detail, err := s.Detail(ctx, "danfe", key, nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	assertPrices(t, detail["items"].([]Record)[0], 8490, 11037, "danfe_xml")
	if detail["record"].(Record)["spread_percent"] != 30.0 {
		t.Fatal(detail)
	}
	list, err := s.List(ctx, "danfe", nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	if list["items"].([]Record)[0]["spread_percent"] != 30.0 {
		t.Fatal(list)
	}
}

func TestPriceInvoiceSelectionPrefersActualXMLCostThenOrderScopeThenNewest(t *testing.T) {
	ctx := context.Background()
	s, db, k := setup(t)
	o, err := s.CreateOrder(ctx, "Pedido", k, "admin")
	if err != nil {
		t.Fatal(err)
	}
	oid := str(o, "id")
	item := Record{"collection_key": k, "order_id": oid, "code": "47107", "size": "P", "color": "106", "value_cents": int64(99900)}
	keys := []string{strings.Repeat("6", 44), strings.Repeat("7", 44), strings.Repeat("8", 44), strings.Repeat("9", 44)}
	add := func(n int, cost, order, date string) {
		t.Helper()
		if _, e := s.ImportXML(ctx, fileRequest(pricingXML(keys[n], cost), k, order), "admin"); e != nil {
			t.Fatal(e)
		}
		db.data["nfe|NFE#"+keys[n]+"|META"]["created_at"] = date
	}
	check := func(n int, cost int64) {
		t.Helper()
		priced, e := s.prices(ctx).manual(item)
		if e != nil {
			t.Fatal(e)
		}
		assertPrices(t, priced, cost, cost, "danfe_xml")
		if str(priced, "price_invoice_key") != keys[n] {
			t.Fatal(priced)
		}
	}
	add(0, "80.00", "", "2026-12-05T12:00:00Z")
	add(1, "84.90", oid, "2026-12-01T12:00:00Z")
	check(1, 8490) // Order-specific note beats a newer collection-wide note.
	add(2, "90.00", oid, "2026-12-02T12:00:00Z")
	check(2, 9000)
	add(3, "", oid, "2026-12-03T12:00:00Z")
	check(2, 9000) // A missing cost never replaces a known XML cost with CSV.
}

type pricingConflictStore struct {
	Store
	beforeAtomic func()
}

func (s *pricingConflictStore) Atomic(ctx context.Context, changes []Change) error {
	if s.beforeAtomic != nil {
		callback := s.beforeAtomic
		s.beforeAtomic = nil
		callback()
	}
	return s.Store.Atomic(ctx, changes)
}

func TestPDFAndInvoiceSpreadCannotOverwriteConcurrentChanges(t *testing.T) {
	ctx := context.Background()
	s, db, k := setup(t)
	s.Documents = memoryDocuments{}
	key := strings.Repeat("6", 44)
	if _, err := s.ImportXML(ctx, fileRequest(pricingXML(key, "84.90"), k, ""), "admin"); err != nil {
		t.Fatal(err)
	}
	metaKey := "nfe|NFE#" + key + "|META"
	concurrent := &pricingConflictStore{Store: db}
	s.DB = concurrent
	concurrent.beforeAtomic = func() {
		db.data[metaKey]["spread_percent"] = 50.0
		db.data[metaKey]["revision"] = int64(1)
	}
	request := fileRequest([]byte("%PDF-1.7\nexample"), k, "")
	if _, err := s.AttachPDF(ctx, key, request, "admin"); !errors.Is(err, ErrConflict) {
		t.Fatal("expected conflict", err)
	}
	if db.data[metaKey]["spread_percent"] != 50.0 || str(db.data[metaKey], "pdf_key") != "" {
		t.Fatal("concurrent spread was overwritten")
	}
	if _, err := s.AttachPDF(ctx, key, request, "admin"); err != nil {
		t.Fatal(err)
	}
	if db.data[metaKey]["spread_percent"] != 50.0 || str(db.data[metaKey], "pdf_key") == "" || revision(db.data[metaKey]) != 2 {
		t.Fatal(db.data[metaKey])
	}
	concurrent.beforeAtomic = func() {
		db.data[metaKey]["pdf_filename"] = "newer.pdf"
		db.data[metaKey]["revision"] = int64(3)
	}
	percent := 30.0
	if _, err := s.UpdateInvoiceSpread(ctx, key, &percent, "admin"); !errors.Is(err, ErrConflict) {
		t.Fatal("expected conflict", err)
	}
	if db.data[metaKey]["spread_percent"] != 50.0 || str(db.data[metaKey], "pdf_filename") != "newer.pdf" {
		t.Fatal(db.data[metaKey])
	}
}
