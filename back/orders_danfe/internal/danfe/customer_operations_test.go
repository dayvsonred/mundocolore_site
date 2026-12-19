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

func mergeFixture(t *testing.T, quantity int) (Service, *memoryStore, string, string, string) {
	t.Helper()
	ctx := context.Background()
	s, db, key := setup(t)
	s.Logs = "logs"
	s.SiteURL = "https://example.test"
	o, err := s.CreateOrder(ctx, "VER5", key, "admin")
	if err != nil {
		t.Fatal(err)
	}
	oid := str(o, "id")
	csv := "COD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE\n004703;00101;4;23,90;Maria\n" + strings.Repeat("004703;00101;4;23,90;Ana\n", quantity)
	if _, err = s.ImportCSV(ctx, fileRequest([]byte(csv), key, oid), "admin"); err != nil {
		t.Fatal(err)
	}
	customers, err := s.ListCustomers(ctx, nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	target, source := "", ""
	for _, c := range records(customers["items"]) {
		if str(c, "name") == "MARIA" {
			target = str(c, "id")
		} else {
			source = str(c, "id")
		}
	}
	return s, db, oid, target, source
}
func startMerge(t *testing.T, s Service, target, source string, settings map[string]string) Record {
	t.Helper()
	ctx := context.Background()
	in := MergeCustomersRequest{ClientIDs: []string{target, source}, TargetID: target, SettingsSources: settings, DryRun: true, RequestID: "test-merge-001"}
	preview, err := s.MergeCustomers(ctx, in, "admin")
	if err != nil {
		t.Fatal(err)
	}
	in.DryRun = false
	in.PreviewToken = str(preview, "preview_token")
	job, err := s.MergeCustomers(ctx, in, "admin")
	if err != nil {
		t.Fatal(err)
	}
	return job
}
func finishMerge(t *testing.T, s Service, job Record) Record {
	t.Helper()
	for steps := 0; str(job, "status") != "complete"; steps++ {
		if steps > 100 {
			t.Fatal("merge did not complete")
		}
		var err error
		job, err = s.CustomerMerge(context.Background(), str(job, "id"), "admin", true)
		if err != nil {
			t.Fatal(err)
		}
	}
	return job
}

func TestCustomerMergeMovesEveryPageRetainsUnitsAndCanResume(t *testing.T) {
	ctx := context.Background()
	s, db, oid, target, source := mergeFixture(t, 185)
	before, err := s.clientOrderRows(ctx, oid, source)
	if err != nil {
		t.Fatal(err)
	}
	original := map[string]Record{}
	for _, r := range before {
		original[str(r, "id")] = clone(r)
	}
	// Already checked units keep their history; this is not an edit or new print.
	r := before[0]
	r["bipado"] = true
	r["bipado_at"] = "2026-12-10T10:00:00Z"
	_ = db.Put(ctx, s.Orders, r, false)
	job := startMerge(t, s, target, source, nil)
	if _, err = s.ClientOrders(ctx, target, nil, 50); !errors.Is(err, ErrConflict) {
		t.Fatal("partial export was exposed", err)
	}
	if _, err = s.OrderDetail(ctx, oid, nil, 50); !errors.Is(err, ErrConflict) {
		t.Fatal("partial order was exposed", err)
	}
	if _, err = s.SaveCustomer(ctx, source, Record{"name": "changed"}, "admin"); !errors.Is(err, ErrConflict) {
		t.Fatal("locked customer editable", err)
	}
	job, err = s.CustomerMerge(ctx, str(job, "id"), "admin", true)
	if err != nil {
		t.Fatal(err)
	}
	if cents(job, "moved_count") < 1 || str(job, "status") != "processing" {
		t.Fatal(job)
	}
	// A new request/browser uses only the persisted operation ID.
	resume, err := s.CustomerMerge(ctx, str(job, "id"), "another-admin", false)
	if err != nil {
		t.Fatal(err)
	}
	job = finishMerge(t, s, resume)
	if cents(job, "moved_count") != 185 {
		t.Fatal(job)
	}
	again, err := s.CustomerMerge(ctx, str(job, "id"), "admin", true)
	if err != nil || cents(again, "moved_count") != 185 {
		t.Fatal(again, err)
	}
	rows, err := s.clientOrderRows(ctx, oid, target)
	if err != nil || len(rows) != 186 {
		t.Fatal(len(rows), err)
	}
	for _, r := range rows {
		if prev := original[str(r, "id")]; prev != nil {
			if str(r, "original_client_id") != source || str(r, "import_id") != str(prev, "import_id") || str(r, "g3pk") != str(prev, "g3pk") || cents(r, "value_cents") != 2390 {
				t.Fatal("provenance lost", r)
			}
			if str(r, "g2pk") != "CLIENT#"+target || str(r, "client_name") != "MARIA" {
				t.Fatal(r)
			}
		}
	}
	kept, _ := db.Get(ctx, s.Orders, str(before[0], "pk"), str(before[0], "sk"))
	if kept["bipado"] != true || str(kept, "bipado_at") == "" {
		t.Fatal("checking lost")
	}
	old, _ := db.Get(ctx, s.Customers, "CLIENT#"+source, "META")
	if str(old, "merged_into") != target {
		t.Fatal(old)
	}
	list, _ := s.ListCustomers(ctx, nil, 100)
	if len(records(list["items"])) != 1 {
		t.Fatal(list)
	}
	doc, err := s.ClientOrderDocument(ctx, oid, target, nil)
	if err != nil || len(records(doc["items"])) != 186 {
		t.Fatal(doc, err)
	}
}

func TestMergeRequiresExplicitReceiptConflictChoiceAndPreservesDates(t *testing.T) {
	ctx := context.Background()
	s, _, oid, target, source := mergeFixture(t, 2)
	if _, err := s.SaveReceiptSettings(ctx, oid, target, Record{"installments": 3, "installment_start_date": "2026-12-20", "fixed_due_day": true}, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveReceiptSettings(ctx, oid, source, Record{"installments": 5, "installment_start_date": "2027-01-10", "fixed_due_day": false}, "admin"); err != nil {
		t.Fatal(err)
	}
	in := MergeCustomersRequest{ClientIDs: []string{target, source}, TargetID: target, DryRun: true, RequestID: "conflict-merge"}
	preview, err := s.MergeCustomers(ctx, in, "admin")
	if err != nil || len(records(preview["conflicts"])) != 1 {
		t.Fatal(preview, err)
	}
	in.DryRun = false
	in.PreviewToken = str(preview, "preview_token")
	if _, err = s.MergeCustomers(ctx, in, "admin"); err == nil {
		t.Fatal("conflict ignored")
	}
	job := startMerge(t, s, target, source, map[string]string{oid: source})
	finishMerge(t, s, job)
	doc, err := s.ClientOrderDocument(ctx, oid, target, nil)
	if err != nil || cents(doc, "installments") != 5 || str(doc, "installment_start_date") != "2027-01-10" {
		t.Fatal(doc, err)
	}
}

func TestMergeDoesNotTurnAnEmptyOriginScheduleIntoDestinationDefault(t *testing.T) {
	ctx := context.Background()
	s, _, oid, target, source := mergeFixture(t, 1)
	if _, err := s.SaveCustomer(ctx, target, Record{"installment_start_date": "2027-01-01", "fixed_due_day": true}, "admin"); err != nil {
		t.Fatal(err)
	}
	finishMerge(t, s, startMerge(t, s, target, source, map[string]string{oid: source}))
	dates, err := s.receiptDates(ctx, oid, target)
	if err != nil || str(dates, "installment_start_date") != "" {
		t.Fatal(dates, err)
	}
	if _, err = s.SaveReceiptSettings(ctx, oid, target, Record{"inherit_dates": true}, "admin"); err != nil {
		t.Fatal(err)
	}
	dates, _ = s.receiptDates(ctx, oid, target)
	if str(dates, "installment_start_date") != "2027-01-01" {
		t.Fatal(dates)
	}
}

func TestMergeRejectsReservationAndStalePreviewWithoutWriting(t *testing.T) {
	ctx := context.Background()
	s, db, oid, target, source := mergeFixture(t, 1)
	in := MergeCustomersRequest{ClientIDs: []string{target, source}, TargetID: target, DryRun: true, RequestID: "stale-merge"}
	preview, err := s.MergeCustomers(ctx, in, "admin")
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := s.clientOrderRows(ctx, oid, source)
	r := rows[0]
	r["revision"] = revision(r) + 1
	_ = db.Put(ctx, s.Orders, r, false)
	in.DryRun = false
	in.PreviewToken = str(preview, "preview_token")
	if _, err = s.MergeCustomers(ctx, in, "admin"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	r["reservation_id"] = "pending"
	_ = db.Put(ctx, s.Orders, r, false)
	in.DryRun = true
	if _, err = s.MergeCustomers(ctx, in, "admin"); err == nil || !strings.Contains(err.Error(), "impressão pendente") {
		t.Fatal(err)
	}
	c, _ := db.Get(ctx, s.Customers, "CLIENT#"+source, "META")
	if str(c, "merge_operation_id") != "" {
		t.Fatal("failed preview locked customer")
	}
}

func TestMergeRetryAndFailedBatchAreIdempotent(t *testing.T) {
	ctx := context.Background()
	s, db, oid, target, source := mergeFixture(t, 90)
	in := MergeCustomersRequest{ClientIDs: []string{target, source}, TargetID: target, DryRun: true, RequestID: "idempotent-merge"}
	preview, _ := s.MergeCustomers(ctx, in, "admin")
	in.DryRun = false
	in.PreviewToken = str(preview, "preview_token")
	job, err := s.MergeCustomers(ctx, in, "admin")
	if err != nil {
		t.Fatal(err)
	}
	retry, err := s.MergeCustomers(ctx, in, "admin")
	if err != nil || str(retry, "id") != str(job, "id") {
		t.Fatal(retry, err)
	}
	db.failAfter = db.writes + 2
	if _, err = s.CustomerMerge(ctx, str(job, "id"), "admin", true); err == nil {
		t.Fatal("expected failure")
	}
	db.failAfter = 0
	checkpoint, _ := s.CustomerMerge(ctx, str(job, "id"), "admin", false)
	if cents(checkpoint, "moved_count") != 0 {
		t.Fatal("partial checkpoint")
	}
	finishMerge(t, s, checkpoint)
	rows, err := s.clientOrderRows(ctx, oid, target)
	if err != nil || len(rows) != 91 {
		t.Fatal(len(rows), err)
	}
}

func TestMergeReimportsOldCustomerNameIntoTheSurvivor(t *testing.T) {
	ctx := context.Background()
	s, _, oid, target, source := mergeFixture(t, 1)
	finishMerge(t, s, startMerge(t, s, target, source, nil))
	req := fileRequest([]byte("COD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE\n0099;001;P;10;Ana\n"), "", oid)
	req.ClientResolutions = map[string]string{"ANA": source}
	if _, err := s.ImportCSV(ctx, req, "admin"); err != nil {
		t.Fatal(err)
	}
	rows, err := s.clientOrderRows(ctx, oid, target)
	if err != nil || len(rows) != 3 {
		t.Fatal(rows, err)
	}
	for _, r := range rows {
		if str(r, "code") == "0099" && str(r, "client_name") != "MARIA" {
			t.Fatal(r)
		}
	}
}

func TestCustomerOperationsRoutesRejectUnknownFields(t *testing.T) {
	s, _, oid, target, _ := mergeFixture(t, 1)
	for _, test := range []struct{ path, body string }{{"/customers-manual/merge", `{"client_ids":[],"extra":true}`}, {fmt.Sprintf("/orders-manual/%s/clients/%s/items", oid, target), `{"quantity":1,"bipado":true}`}} {
		response := Serve(context.Background(), s, events.APIGatewayProxyRequest{HTTPMethod: "POST", Path: test.path, Body: test.body}, "admin")
		if response.StatusCode != 400 {
			t.Fatal(response)
		}
	}
	response := Serve(context.Background(), s, events.APIGatewayProxyRequest{HTTPMethod: "POST", Path: "/customers-manual/merge", Body: `{"client_ids":["x"],"target_id":"x","dry_run":true}`}, "admin")
	if response.StatusCode != 400 {
		b, _ := json.Marshal(response)
		t.Fatal(string(b))
	}
}

type missingCustomerIndex struct{ Store }

func (s missingCustomerIndex) Page(ctx context.Context, table, index, pk, prefix string, limit int, cursor string) ([]Record, string, error) {
	if index == "g2" && strings.HasPrefix(pk, "CLIENT#") {
		return []Record{}, "", nil
	}
	return s.Store.Page(ctx, table, index, pk, prefix, limit, cursor)
}
func TestTransferredItemsAndOrderOptionsDoNotDependOnIndexPropagation(t *testing.T) {
	ctx := context.Background()
	s, db, oid, target, source := mergeFixture(t, 105)
	s.DB = missingCustomerIndex{Store: db}
	job := startMerge(t, s, target, source, nil)
	finishMerge(t, s, job)
	opts, err := s.ClientOrderOptions(ctx, target)
	if err != nil || len(records(opts["orders"])) != 1 {
		t.Fatal(opts, err)
	}
	q := map[string]string{}
	count := 0
	seen := map[string]bool{}
	for loops := 0; loops < 200; loops++ {
		page, err := s.ClientOrders(ctx, target, q, 7)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range records(page["items"]) {
			if seen[str(r, "id")] {
				t.Fatal("duplicate across pages")
			}
			seen[str(r, "id")] = true
			count++
		}
		q["cursor"] = str(page, "next_cursor")
		if q["cursor"] == "" {
			break
		}
	}
	if count != 106 {
		t.Fatal(count)
	}
	page, err := s.ClientOrders(ctx, target, map[string]string{"order_id": oid, "checked": "true"}, 10)
	if err != nil || len(records(page["items"])) != 0 {
		t.Fatal(page, err)
	}
}
func TestMergeRaceWithAReservedPrintDoesNotAcquireAnyLocks(t *testing.T) {
	ctx := context.Background()
	s, db, oid, target, source := mergeFixture(t, 1)
	in := MergeCustomersRequest{ClientIDs: []string{target, source}, TargetID: target, DryRun: true, RequestID: "merge-print-race"}
	preview, err := s.MergeCustomers(ctx, in, "admin")
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := s.clientOrderRows(ctx, oid, source)
	s.DB = &itemRaceStore{Store: db, beforeAtomic: func() {
		r := rows[0]
		r["reservation_id"] = "print-pending"
		r["revision"] = revision(r) + 1
		_ = db.Put(ctx, s.Orders, r, false)
		o, _ := db.Get(ctx, s.Orders, "ORDER#"+oid, "META")
		o["revision"] = revision(o) + 1
		_ = db.Put(ctx, s.Orders, o, false)
	}}
	in.DryRun = false
	in.PreviewToken = str(preview, "preview_token")
	if _, err = s.MergeCustomers(ctx, in, "admin"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	c, _ := db.Get(ctx, s.Customers, "CLIENT#"+source, "META")
	if str(c, "merge_operation_id") != "" {
		t.Fatal("partial locks acquired")
	}
}

func TestMergePreservesDifferentCollectionsAndOriginOnlyOrderSettings(t *testing.T) {
	ctx := context.Background()
	s, db, oid, target, source := mergeFixture(t, 1)
	key := "OTHER#2027#winter"
	db.data["products|COLLECTION#"+key+"|"] = Record{"entity_type": "collection", "collection_key": key, "name": "Inverno", "brand_key": "OTHER", "year": "2027"}
	other, err := s.CreateOrder(ctx, "INV7", key, "admin")
	if err != nil {
		t.Fatal(err)
	}
	otherID := str(other, "id")
	req := fileRequest([]byte("COD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE\n009;002;P;20;Ana\n"), key, otherID)
	req.ClientResolutions = map[string]string{"ANA": source}
	if _, err = s.ImportCSV(ctx, req, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveReceiptSettings(ctx, otherID, source, Record{"installments": 7, "installment_start_date": "2027-02-15", "fixed_due_day": true}, "admin"); err != nil {
		t.Fatal(err)
	}
	finishMerge(t, s, startMerge(t, s, target, source, nil))
	options, err := s.ClientOrderOptions(ctx, target)
	if err != nil || len(records(options["orders"])) != 2 {
		t.Fatal(options, err)
	}
	rows, err := s.clientOrderRows(ctx, otherID, target)
	if err != nil || len(rows) != 1 || str(rows[0], "collection_key") != key || str(rows[0], "order_id") != otherID {
		t.Fatal(rows, err)
	}
	doc, err := s.ClientOrderDocument(ctx, otherID, target, nil)
	if err != nil || cents(doc, "installments") != 7 || str(doc, "installment_start_date") != "2027-02-15" || doc["fixed_due_day"] != true {
		t.Fatal(doc, err)
	}
	if original, err := s.ClientOrderDocument(ctx, oid, target, nil); err != nil || len(records(original["items"])) != 2 {
		t.Fatal(original, err)
	}
}
