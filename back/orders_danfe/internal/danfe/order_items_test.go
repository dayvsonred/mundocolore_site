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

func editableFixture(t *testing.T) (Service, *memoryStore, string, string, []Record) {
	t.Helper()
	ctx := context.Background()
	s, db, k := setup(t)
	s.Logs = "logs"
	db.data["products|COLLECTION#"+k+"|"]["spread_default_percent"] = 30.0
	o, err := s.CreateOrder(ctx, "VER5", k, "admin")
	if err != nil {
		t.Fatal(err)
	}
	oid := str(o, "id")
	if _, err = s.ImportCSV(ctx, fileRequest([]byte("COD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE\n47107;106;P;999;Maria\n47107;106;P;999;Maria\n90000;Azul;01;20;João\n"), k, oid), "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ImportXML(ctx, fileRequest(pricingXML(strings.Repeat("4", 44), "10.00"), k, oid), "admin"); err != nil {
		t.Fatal(err)
	}
	d, err := s.Detail(ctx, "orders-manual", oid, map[string]string{"code": "47107"}, 100)
	if err != nil {
		t.Fatal(err)
	}
	return s, db, oid, k, d["items"].([]Record)
}

func editRequest(r Record) ItemEditRequest {
	rev := revision(r)
	return ItemEditRequest{Code: "90000", Color: "Azul", Size: "01", Reason: "Correção do CSV", ExpectedRevision: &rev, DryRun: true}
}

func TestEditOnlySelectedUnitReindexesPricesAndAudits(t *testing.T) {
	ctx := context.Background()
	s, db, oid, _, items := editableFixture(t)
	in := editRequest(items[0])
	writes := db.writes
	preview, err := s.EditOrderItem(ctx, oid, str(items[0], "id"), in, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if db.writes != writes {
		t.Fatal("preview wrote to database")
	}
	assertPrices(t, preview["before"].(Record), 1000, 1300, "danfe_xml")
	assertPrices(t, preview["item"].(Record), 99900, 129870, "csv")
	in.DryRun, in.PreviewToken = false, str(preview, "preview_token")
	result, err := s.EditOrderItem(ctx, oid, str(items[0], "id"), in, "admin")
	if err != nil {
		t.Fatal(err)
	}
	updated := result["item"].(Record)
	if revision(updated) != 1 || str(updated, "client_id") != str(items[0], "client_id") || str(updated, "import_id") != str(items[0], "import_id") {
		t.Fatal(updated)
	}
	if len(records(updated["invoices"])) != 0 || str(updated, "price_invoice_key") != "" {
		t.Fatal("stale invoice retained", updated)
	}
	sk, _ := itemSK(str(items[0], "id"))
	stored, _ := db.Get(ctx, s.Orders, "ORDER#"+oid, sk)
	if str(stored, "g3pk") != "VARIANT#"+str(stored, "collection_key")+"#90000#1#AZUL" || cents(stored, "value_cents") != 99900 {
		t.Fatal(stored)
	}
	sk, _ = itemSK(str(items[1], "id"))
	other, _ := db.Get(ctx, s.Orders, "ORDER#"+oid, sk)
	if str(other, "code") != "47107" || revision(other) != 0 {
		t.Fatal("another repeated unit changed", other)
	}
	lookup, err := s.LookupEAN(ctx, "7900333550780", nil)
	if err != nil || len(records(lookup["clients"])) != 1 || len(records(records(lookup["clients"])[0]["items"])) != 1 {
		t.Fatal("old variant still matched edited unit", lookup, err)
	}
	audits := 0
	for _, r := range db.data {
		if str(r, "event") == "manual_item_updated" {
			audits++
			if str(r, "created_by") != "admin" || str(r, "reason") != in.Reason || r["before"] == nil || r["after"] == nil {
				t.Fatal(r)
			}
		}
	}
	if audits != 1 {
		t.Fatal("missing atomic audit")
	}
	if _, err = s.EditOrderItem(ctx, oid, str(items[0], "id"), in, "admin"); !errors.Is(err, ErrConflict) {
		t.Fatal("stale save accepted", err)
	}
	// Correcting the unit back restores the XML price through the same rules.
	rev := revision(updated)
	in = ItemEditRequest{Code: "47107", Color: "106", Size: "P", Reason: "Restaurar variante", ExpectedRevision: &rev, DryRun: true}
	preview, err = s.EditOrderItem(ctx, oid, str(updated, "id"), in, "admin")
	if err != nil {
		t.Fatal(err)
	}
	assertPrices(t, preview["item"].(Record), 1000, 1300, "danfe_xml")
}

func TestItemEditRejectsChangedPricesBlockedAndInvalidItems(t *testing.T) {
	ctx := context.Background()
	s, db, oid, _, items := editableFixture(t)
	r := items[0]
	in := editRequest(r)
	preview, err := s.EditOrderItem(ctx, oid, str(r, "id"), in, "admin")
	if err != nil {
		t.Fatal(err)
	}
	percent := 50.0
	if _, err = s.UpdateInvoiceSpread(ctx, strings.Repeat("4", 44), &percent, "admin"); err != nil {
		t.Fatal(err)
	}
	in.DryRun, in.PreviewToken = false, str(preview, "preview_token")
	if _, err = s.EditOrderItem(ctx, oid, str(r, "id"), in, "admin"); !errors.Is(err, ErrConflict) {
		t.Fatal("changed prices accepted", err)
	}
	for _, state := range []Record{{"bipado": true}, {"reservation_id": "pending-print"}} {
		sk, _ := itemSK(str(r, "id"))
		stored, _ := db.Get(ctx, s.Orders, "ORDER#"+oid, sk)
		merge(stored, state)
		_ = db.Put(ctx, s.Orders, stored, false)
		in.DryRun = true
		if _, err = s.EditOrderItem(ctx, oid, str(r, "id"), in, "admin"); !errors.Is(err, ErrConflict) {
			t.Fatal("blocked item accepted", err)
		}
		delete(stored, "bipado")
		delete(stored, "reservation_id")
		_ = db.Put(ctx, s.Orders, stored, false)
	}
	for _, bad := range []ItemEditRequest{
		{Code: "9", Color: "1", Size: "P", Reason: "x"},
		{Code: "", Color: "1", Size: "P", Reason: "x", ExpectedRevision: in.ExpectedRevision},
		{Code: "9", Color: "1", Size: "P", Reason: "", ExpectedRevision: in.ExpectedRevision},
		{Code: "9#1", Color: "1", Size: "P", Reason: "x", ExpectedRevision: in.ExpectedRevision},
		{Code: "9", Color: "1", Size: "P\n", Reason: "x", ExpectedRevision: in.ExpectedRevision},
	} {
		if _, err = s.EditOrderItem(ctx, oid, str(r, "id"), bad, "admin"); err == nil {
			t.Fatal("invalid edit accepted", bad)
		}
	}
	in = editRequest(r)
	if _, err = s.EditOrderItem(ctx, "another-order", str(r, "id"), in, "admin"); err == nil {
		t.Fatal("cross-order edit accepted")
	}
	if _, err = s.EditOrderItem(ctx, oid, str(r, "id"), in, ""); err == nil {
		t.Fatal("anonymous edit accepted")
	}
	in.DryRun = false
	in.PreviewToken = ""
	if _, err = s.EditOrderItem(ctx, oid, str(r, "id"), in, "admin"); !errors.Is(err, ErrConflict) {
		t.Fatal("unconfirmed edit accepted")
	}
	// Fields outside the edit contract must not be silently accepted.
	body := fmt.Sprintf(`{"code":"9","color":"1","size":"P","reason":"x","expected_revision":0,"dry_run":true,"client_id":"another-client"}`)
	resp := Serve(ctx, s, events.APIGatewayProxyRequest{HTTPMethod: "PATCH", Path: "/orders-manual/" + oid + "/items/" + str(r, "id"), Body: body}, "admin")
	if resp.StatusCode != 400 {
		t.Fatal(resp)
	}
}

func TestOrderItemFiltersUseEffectivePricesAndAllSizes(t *testing.T) {
	ctx := context.Background()
	s, db, oid, _, items := editableFixture(t)
	sk, _ := itemSK(str(items[0], "id"))
	r, _ := db.Get(ctx, s.Orders, "ORDER#"+oid, sk)
	r["bipado"] = true
	_ = db.Put(ctx, s.Orders, r, false)
	for _, tc := range []struct {
		q    map[string]string
		want int
	}{
		{map[string]string{"client": "maria", "code": "471", "color": "106", "size": "P", "checked": "true", "cost_min_cents": "1000", "cost_max_cents": "1000", "sale_min_cents": "1300", "sale_max_cents": "1300", "invoice_status": "linked", "invoice_q": "7900333550780"}, 1},
		{map[string]string{"client": "joao", "size": "1", "color": "azul", "invoice_status": "pending"}, 1},
		{map[string]string{"checked": "false", "invoice_status": "linked"}, 1},
		{map[string]string{"cost_max_cents": "999"}, 0},
		{map[string]string{"invoice_q": "not-found"}, 0},
	} {
		d, err := s.Detail(ctx, "orders-manual", oid, tc.q, 100)
		if err != nil || len(records(d["items"])) != tc.want {
			t.Fatal(tc, d, err)
		}
	}
	options, err := s.OrderItemOptions(ctx, oid)
	if err != nil || fmt.Sprint(options["sizes"]) != "[01 P]" {
		t.Fatal(options, err)
	}
	for _, q := range []map[string]string{{"cost_min_cents": "-1"}, {"sale_min_cents": "100", "sale_max_cents": "50"}, {"sale_max_cents": "NaN"}, {"checked": "yes"}, {"invoice_status": "x"}} {
		if _, err := s.Detail(ctx, "orders-manual", oid, q, 100); err == nil {
			t.Fatal("invalid filter accepted", q)
		}
	}
}

func TestFilteredOrderPaginationResumesAcrossStoragePages(t *testing.T) {
	ctx := context.Background()
	s, _, k := setup(t)
	o, _ := s.CreateOrder(ctx, "Longo", k, "admin")
	oid := str(o, "id")
	csv := "COD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE\n"
	for n := 1; n <= 111; n++ {
		code := "10000"
		if n == 1 || n == 40 || n == 110 {
			code = "99999"
		}
		csv += code + ";106;P;10;Maria\n"
	}
	if _, err := s.ImportCSV(ctx, fileRequest([]byte(csv), k, oid), "admin"); err != nil {
		t.Fatal(err)
	}
	q := map[string]string{"code": "99999"}
	ids := map[string]bool{}
	pages := 0
	for {
		d, err := s.Detail(ctx, "orders-manual", oid, q, 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range records(d["items"]) {
			if ids[str(r, "id")] {
				t.Fatal("duplicate across pages")
			}
			ids[str(r, "id")] = true
		}
		q["cursor"] = str(d, "next_cursor")
		pages++
		if q["cursor"] == "" {
			break
		}
		if pages > 20 {
			t.Fatal("cursor did not finish")
		}
		if _, err := s.Detail(ctx, "orders-manual", oid, map[string]string{"code": "other", "cursor": q["cursor"]}, 1); err == nil {
			t.Fatal("cursor accepted with different filters")
		}
	}
	if len(ids) != 3 || pages < 3 {
		t.Fatal(ids, pages)
	}
}

func TestItemEditInvalidatesPreparedSearchesButPreservesSnapshots(t *testing.T) {
	ctx := context.Background()
	s, _, oid, _, items := editableFixture(t)
	before, err := s.PrintingLookup(ctx, Record{"request_id": "before-edit", "ean": "7900333550780", "kind": "label"}, "admin")
	if err != nil || str(before, "status") != "ready" {
		t.Fatal(before, err)
	}
	order, err := s.PrintingLookup(ctx, Record{"request_id": "order-before-edit", "ean": "7900333550780", "kind": "order"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	in := editRequest(items[0])
	preview, err := s.EditOrderItem(ctx, oid, str(items[0], "id"), in, "admin")
	if err != nil {
		t.Fatal(err)
	}
	in.DryRun = false
	in.PreviewToken = str(preview, "preview_token")
	if _, err = s.EditOrderItem(ctx, oid, str(items[0], "id"), in, "admin"); err != nil {
		t.Fatal(err)
	}
	for _, v := range []Record{before, order} {
		if _, err = s.PreparePrint(ctx, str(v, "id"), Record{"request_id": str(v, "id"), "transport": "windows"}, "admin"); err == nil || !strings.Contains(err.Error(), "nova busca") {
			t.Fatal("stale print accepted", err)
		}
	}
	if _, err = s.CreateReceipt(ctx, str(order, "id"), Record{"request_id": "stale-receipt", "mode": "all"}, "admin"); err == nil {
		t.Fatal("stale receipt accepted")
	}
	// History remains immutable and the unauthenticated QR has no private prices.
	snap, err := s.snapshot(ctx, str(before["document"].(Record), "document_id"), false)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(snap)
	if strings.Contains(string(b), "sale_price_cents") {
		t.Fatal("private prices leaked")
	}
	for _, r := range records(snap["items"]) {
		if str(r, "code") != "47107" {
			t.Fatal("historical snapshot overwritten", r)
		}
	}
	fresh, err := s.PrintingLookup(ctx, Record{"request_id": "after-edit", "ean": "7900333550780", "kind": "label"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.PreparePrint(ctx, str(fresh, "id"), Record{"request_id": "fresh-print", "transport": "windows"}, "admin"); err != nil {
		t.Fatal("fresh lookup rejected", err)
	}
}

type itemRaceStore struct {
	Store
	beforeAtomic func()
	staleVariant Record
}

func (s *itemRaceStore) Atomic(ctx context.Context, changes []Change) error {
	if s.beforeAtomic != nil {
		f := s.beforeAtomic
		s.beforeAtomic = nil
		f()
	}
	return s.Store.Atomic(ctx, changes)
}

func (s *itemRaceStore) Page(ctx context.Context, table, index, pk, prefix string, limit int, cursor string) ([]Record, string, error) {
	if s.staleVariant != nil && index == "g3" && pk == str(s.staleVariant, "g3pk") {
		return []Record{s.staleVariant}, "", nil
	}
	return s.Store.Page(ctx, table, index, pk, prefix, limit, cursor)
}

func TestConcurrentReservationDoesNotPartiallySaveItemOrAudit(t *testing.T) {
	ctx := context.Background()
	s, db, oid, _, items := editableFixture(t)
	r := items[0]
	in := editRequest(r)
	preview, err := s.EditOrderItem(ctx, oid, str(r, "id"), in, "admin")
	if err != nil {
		t.Fatal(err)
	}
	sk, _ := itemSK(str(r, "id"))
	orderBefore, _ := db.Get(ctx, s.Orders, "ORDER#"+oid, "META")
	s.DB = &itemRaceStore{Store: db, beforeAtomic: func() {
		live, _ := db.Get(ctx, s.Orders, "ORDER#"+oid, sk)
		live["revision"], live["reservation_id"] = revision(live)+1, "concurrent-print"
		if err := db.Put(ctx, s.Orders, live, false); err != nil {
			t.Fatal(err)
		}
	}}
	in.DryRun, in.PreviewToken = false, str(preview, "preview_token")
	if _, err = s.EditOrderItem(ctx, oid, str(r, "id"), in, "admin"); !errors.Is(err, ErrConflict) {
		t.Fatal("concurrent reservation overwritten", err)
	}
	live, _ := db.Get(ctx, s.Orders, "ORDER#"+oid, sk)
	if str(live, "code") != str(r, "code") || str(live, "reservation_id") != "concurrent-print" {
		t.Fatal(live)
	}
	orderAfter, _ := db.Get(ctx, s.Orders, "ORDER#"+oid, "META")
	if revision(orderBefore) != revision(orderAfter) {
		t.Fatal("order partially updated")
	}
	for _, entry := range db.data {
		if str(entry, "event") == "manual_item_updated" {
			t.Fatal("audit saved for rejected edit")
		}
	}
}

func TestEANLookupRejectsAnOutdatedVariantIndexAfterEdit(t *testing.T) {
	ctx := context.Background()
	s, db, oid, _, items := editableFixture(t)
	r := items[0]
	sk, _ := itemSK(str(r, "id"))
	stale, _ := db.Get(ctx, s.Orders, "ORDER#"+oid, sk)
	in := editRequest(r)
	preview, err := s.EditOrderItem(ctx, oid, str(r, "id"), in, "admin")
	if err != nil {
		t.Fatal(err)
	}
	in.DryRun, in.PreviewToken = false, str(preview, "preview_token")
	if _, err = s.EditOrderItem(ctx, oid, str(r, "id"), in, "admin"); err != nil {
		t.Fatal(err)
	}
	s.DB = &itemRaceStore{Store: db, staleVariant: stale}
	lookup, err := s.LookupEAN(ctx, "7900333550780", nil)
	if err != nil || len(records(lookup["clients"])) != 0 {
		t.Fatal("stale index returned edited item", lookup, err)
	}
}
