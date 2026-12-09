package danfe

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

func TestInstallmentCalendarAndCentDistribution(t *testing.T) {
	for _, tc := range []struct {
		start string
		fixed bool
		dates []string
	}{
		{"2026-11-10", false, []string{"2026-11-10", "2026-12-10", "2027-01-09"}},
		{"2026-11-20", true, []string{"2026-11-20", "2026-12-20", "2027-01-20"}},
		{"2027-01-31", true, []string{"2027-01-31", "2027-02-28", "2027-03-31"}},
		{"2028-01-31", true, []string{"2028-01-31", "2028-02-29", "2028-03-31"}},
		{"2028-02-29", true, []string{"2028-02-29", "2028-03-29", "2028-04-29"}},
	} {
		rows, err := installmentSchedule(1001, 3, Record{"installment_start_date": tc.start, "fixed_due_day": tc.fixed})
		if err != nil {
			t.Fatal(err)
		}
		var sum int64
		for i, row := range rows {
			if str(row, "due_date") != tc.dates[i] || cents(row, "number") != int64(i+1) {
				t.Fatal(rows)
			}
			sum += cents(row, "amount_cents")
		}
		if sum != 1001 || cents(rows[0], "amount_cents") != 334 || cents(rows[2], "amount_cents") != 333 {
			t.Fatal(rows)
		}
	}
	for _, r := range []Record{{"installment_start_date": "2026-02-30"}, {"installment_start_date": "10/11/2026"}, {"fixed_due_day": true}, {"installment_start_date": "9999-12-31"}} {
		if _, err := installmentSchedule(10, 3, r); err == nil {
			t.Fatal("invalid date accepted", r)
		}
	}
	rows, err := installmentSchedule(0, 3, Record{})
	if err != nil || len(rows) != 3 || cents(rows[0], "amount_cents") != 0 || str(rows[0], "due_date") != "" {
		t.Fatal(rows, err)
	}
}

func TestDateInheritanceAndBulkDoNotPinInstallmentCountOrOtherGroups(t *testing.T) {
	ctx := context.Background()
	s, db, oid, k, items := editableFixture(t)
	cid := str(items[0], "client_id")
	if _, err := s.UpdateInvoiceInstallments(ctx, strings.Repeat("4", 44), Record{"installments": 6}, "admin"); err != nil {
		t.Fatal(err)
	}
	info, err := s.OrderDates(ctx, oid)
	if err != nil {
		t.Fatal(err)
	}
	rev := revision(info["order"].(Record))
	o, err := s.SaveOrderDates(ctx, oid, OrderDatesRequest{StartDate: "2026-11-10", ExpectedRevision: &rev}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	dates, _ := s.receiptDates(ctx, oid, cid)
	if str(dates, "schedule_source") != "order" {
		t.Fatal(dates)
	}
	if _, err = s.SaveCustomer(ctx, cid, Record{"installment_start_date": "2026-11-20", "fixed_due_day": true}, "admin"); err != nil {
		t.Fatal(err)
	}
	dates, _ = s.receiptDates(ctx, oid, cid)
	if str(dates, "schedule_source") != "customer" || str(dates, "installment_start_date") != "2026-11-20" {
		t.Fatal(dates)
	}
	info, _ = s.OrderDates(ctx, oid)
	clients := []OrderDatesClient{}
	for _, c := range records(info["clients"]) {
		v := revision(c)
		clients = append(clients, OrderDatesClient{ID: str(c, "id"), ExpectedRevision: &v})
	}
	scheduleRev := cents(o, "schedule_revision")
	if _, err = s.ApplyOrderDates(ctx, oid, ApplyOrderDatesRequest{ScheduleRevision: &scheduleRev, Clients: clients}, "admin"); err != nil {
		t.Fatal(err)
	}
	dates, _ = s.receiptDates(ctx, oid, cid)
	if str(dates, "schedule_source") != "client_order" || str(dates, "installment_start_date") != "2026-11-10" {
		t.Fatal(dates)
	}
	r, _ := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "CLIENT#"+cid)
	if r["installments"] != nil {
		t.Fatal("dates pinned a default count", r)
	}
	rows, _ := s.clientOrderRows(ctx, oid, cid)
	n, err := s.receiptInstallments(ctx, oid, cid, rows)
	if err != nil || n != 6 {
		t.Fatal(n, err)
	}
	other, _ := s.CreateOrder(ctx, "Outro grupo", k, "admin")
	req := fileRequest([]byte("COD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE\n47107;106;P;10;Maria\n"), k, str(other, "id"))
	req.ClientResolutions = map[string]string{"MARIA": cid}
	if _, err = s.ImportCSV(ctx, req, "admin"); err != nil {
		t.Fatal(err)
	}
	dates, _ = s.receiptDates(ctx, str(other, "id"), cid)
	if str(dates, "schedule_source") != "customer" {
		t.Fatal("bulk affected another group", dates)
	}
	if _, err = s.SaveReceiptSettings(ctx, oid, cid, Record{"inherit_dates": true, "expected_revision": revision(r)}, "admin"); err != nil {
		t.Fatal(err)
	}
	dates, _ = s.receiptDates(ctx, oid, cid)
	if str(dates, "schedule_source") != "customer" {
		t.Fatal(dates)
	}
	if _, err = s.SaveCustomer(ctx, cid, Record{"installment_start_date": "", "fixed_due_day": false}, "admin"); err != nil {
		t.Fatal(err)
	}
	dates, _ = s.receiptDates(ctx, oid, cid)
	if str(dates, "schedule_source") != "order" {
		t.Fatal(dates)
	}
	_ = db
}

func TestSchedulesReachSelectedExportsAndFrozenPrintDocuments(t *testing.T) {
	ctx := context.Background()
	s, db, oid, _, items := editableFixture(t)
	s.SiteURL = "https://mundocolorestore.com"
	cid := str(items[0], "client_id")
	if _, err := s.SaveCustomer(ctx, cid, Record{"installment_start_date": "2026-11-10"}, "admin"); err != nil {
		t.Fatal(err)
	}
	doc, err := s.ClientSelectedOrderDocument(ctx, oid, cid, SelectedDocumentRequest{ItemIDs: []string{str(items[0], "id")}})
	if err != nil || len(records(doc["installment_schedule"])) != 3 || cents(doc, "total_sale_price_cents") != 1300 {
		t.Fatal(doc, err)
	}
	if str(records(doc["installment_schedule"])[2], "due_date") != "2027-01-09" {
		t.Fatal(doc)
	}
	v, err := s.PrintingLookup(ctx, Record{"request_id": "dated", "ean": "7900333550780", "kind": "order"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	vid := str(v, "id")
	printed := v["document"].(Record)
	if str(records(printed["installment_schedule"])[0], "due_date") != "2026-11-10" {
		t.Fatal(printed)
	}
	p, err := s.PreparePrint(ctx, vid, Record{"request_id": "before-date-change", "transport": "mock"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.UpdatePrintingInstallments(ctx, vid, Record{"installments": 4}, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveCustomer(ctx, cid, Record{"installment_start_date": "2026-11-20", "fixed_due_day": true}, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.PreparePrint(ctx, vid, Record{"request_id": "after-date-change", "transport": "mock"}, "admin"); err == nil || !strings.Contains(err.Error(), "Datas") {
		t.Fatal("stale document accepted", err)
	}
	history, err := s.snapshot(ctx, str(printed, "document_id"), true)
	if err != nil || str(records(history["installment_schedule"])[0], "due_date") != "2026-11-10" {
		t.Fatal("historical dates changed", history, err)
	}
	if len(records(history["installment_schedule"])) != 4 {
		t.Fatal("count update lost schedule", history)
	}
	retry, err := s.PreparePrint(ctx, vid, Record{"request_id": "before-date-change", "transport": "mock"}, "admin")
	if err != nil || str(retry, "print_id") != str(p, "print_id") {
		t.Fatal(err)
	}
	fresh, err := s.PrintingLookup(ctx, Record{"request_id": "new-date", "ean": "7900333550780", "kind": "order"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	fd := fresh["document"].(Record)
	if str(records(fd["installment_schedule"])[1], "due_date") != "2026-12-20" {
		t.Fatal(fd)
	}
	publicDoc, err := s.PublicOrder(ctx, strings.TrimPrefix(str(fd, "qr_content"), s.SiteURL+"/pedido-publico/"))
	b, _ := json.Marshal(publicDoc)
	if err != nil || strings.Contains(string(b), "due_date") || strings.Contains(string(b), "installment_schedule") {
		t.Fatal("private schedule leaked", publicDoc, err)
	}
	// Old snapshots without a schedule retain their original undated display.
	for key, r := range db.data {
		if str(r, "pk") == "SNAPSHOT#"+str(printed, "document_id") && str(r, "sk") == "META" {
			delete(r, "installment_start_date")
			delete(r, "fixed_due_day")
			delete(r, "schedule_fingerprint")
			db.data[key] = r
		}
	}
	legacy, err := s.snapshot(ctx, str(printed, "document_id"), true)
	if err != nil || str(records(legacy["installment_schedule"])[0], "due_date") != "" {
		t.Fatal(legacy, err)
	}
}

func TestDateValidationConcurrencyAndRoutes(t *testing.T) {
	ctx := context.Background()
	s, _, oid, _, items := editableFixture(t)
	cid := str(items[0], "client_id")
	for _, in := range []Record{{"installment_start_date": "2027-02-29"}, {"installment_start_date": 123}, {"fixed_due_day": "true"}, {"fixed_due_day": true}} {
		if _, err := s.SaveCustomer(ctx, cid, in, "admin"); err == nil {
			t.Fatal("invalid customer date accepted", in)
		}
	}
	o, _ := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
	rev := revision(o)
	if _, err := s.SaveOrderDates(ctx, oid, OrderDatesRequest{StartDate: "2026-11-10", ExpectedRevision: &rev}, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveOrderDates(ctx, oid, OrderDatesRequest{StartDate: "2026-12-10", ExpectedRevision: &rev}, "admin"); !errors.Is(err, ErrConflict) {
		t.Fatal("stale default accepted", err)
	}
	for _, body := range []string{`{"fixed_due_day":true}`, `{"installment_start_date":"2026-11-10","fixed_due_day":"true","expected_revision":0}`, `{"installment_start_date":"2026-11-10","expected_revision":0,"extra":1}`} {
		r := Serve(ctx, s, events.APIGatewayProxyRequest{HTTPMethod: "PATCH", Path: "/orders-manual/" + oid + "/installment-dates", Body: body}, "admin")
		if r.StatusCode != 400 {
			t.Fatal(r)
		}
	}
	r := Serve(ctx, s, events.APIGatewayProxyRequest{HTTPMethod: "GET", Path: "/orders-manual/" + oid + "/installment-dates"}, "admin")
	if r.StatusCode != 200 {
		t.Fatal(r)
	}
}

func TestBulkDatesPreserveExistingCountsAndRejectConcurrentChangesAtomically(t *testing.T) {
	ctx := context.Background()
	s, db, oid, _, items := editableFixture(t)
	cid := str(items[0], "client_id")
	if _, err := s.SaveReceiptSettings(ctx, oid, cid, Record{"installments": 5}, "admin"); err != nil {
		t.Fatal(err)
	}
	o, _ := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
	rev := revision(o)
	o, err := s.SaveOrderDates(ctx, oid, OrderDatesRequest{StartDate: "2026-11-20", Fixed: true, ExpectedRevision: &rev}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	info, _ := s.OrderDates(ctx, oid)
	clients := []OrderDatesClient{}
	for _, c := range records(info["clients"]) {
		v := revision(c)
		clients = append(clients, OrderDatesClient{ID: str(c, "id"), ExpectedRevision: &v})
	}
	sr := cents(o, "schedule_revision")
	if _, err = s.ApplyOrderDates(ctx, oid, ApplyOrderDatesRequest{ScheduleRevision: &sr, Clients: clients}, "admin"); err != nil {
		t.Fatal(err)
	}
	r, _ := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "CLIENT#"+cid)
	if cents(r, "installments") != 5 {
		t.Fatal("explicit count overwritten", r)
	}
	writes := db.writes
	if _, err = s.ApplyOrderDates(ctx, oid, ApplyOrderDatesRequest{ScheduleRevision: &sr, Clients: clients}, "admin"); !errors.Is(err, ErrConflict) {
		t.Fatal("stale batch accepted", err)
	}
	if db.writes != writes {
		t.Fatal("stale batch partially wrote")
	}
	info, _ = s.OrderDates(ctx, oid)
	clients = nil
	for _, c := range records(info["clients"]) {
		v := revision(c)
		clients = append(clients, OrderDatesClient{ID: str(c, "id"), ExpectedRevision: &v})
	}
	s.DB = &itemRaceStore{Store: db, beforeAtomic: func() {
		live := db.data[s.Orders+"|ORDER#"+oid+"|CLIENT#"+cid]
		live["revision"] = revision(live) + 1
		live["installments"] = 7
	}}
	if _, err = s.ApplyOrderDates(ctx, oid, ApplyOrderDatesRequest{ScheduleRevision: &sr, Clients: clients}, "admin"); !errors.Is(err, ErrConflict) {
		t.Fatal("concurrent count lost", err)
	}
	r, _ = db.Get(ctx, s.Orders, "ORDER#"+oid, "CLIENT#"+cid)
	if cents(r, "installments") != 7 {
		t.Fatal(r)
	}
}

func TestCheckedAndLatestReceiptsCarryDatesForTheirOwnSubtotals(t *testing.T) {
	ctx := context.Background()
	s, db, oid, cid, _, _ := checkedReceiptFixture(t, 3)
	if _, err := s.SaveCustomer(ctx, cid, Record{"installment_start_date": "2026-11-10"}, "admin"); err != nil {
		t.Fatal(err)
	}
	rows, _ := s.clientOrderRows(ctx, oid, cid)
	for index, r := range rows[:2] {
		r["bipado"] = true
		r["bipado_at"] = []string{"2026-12-01T10:00:00Z", "2026-12-02T10:00:00Z"}[index]
		if err := db.Put(ctx, s.Orders, r, false); err != nil {
			t.Fatal(err)
		}
	}
	v, err := s.PrintingLookup(ctx, Record{"request_id": "dated-checked", "ean": "7900333550780", "kind": "order"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.SelectPrinting(ctx, str(v, "id"), Record{"order_id": oid, "client_id": cid}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"checked", "latest"} {
		in := Record{"request_id": "dated-" + mode, "mode": mode}
		if mode == "latest" {
			in["limit"] = 1
		}
		res, err := s.CreateReceipt(ctx, str(v, "id"), in, "admin")
		if err != nil {
			t.Fatal(err)
		}
		doc := res["document"].(Record)
		schedule := records(doc["installment_schedule"])
		expected := int64(2000)
		if mode == "latest" {
			expected = 1000
		}
		var total int64
		for _, p := range schedule {
			total += cents(p, "amount_cents")
		}
		if total != expected || cents(doc, "total_sale_price_cents") != expected || str(schedule[2], "due_date") != "2027-01-09" {
			t.Fatal(doc)
		}
	}
}
