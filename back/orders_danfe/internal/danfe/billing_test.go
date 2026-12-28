package danfe

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

func billingInput(t *testing.T, s Service, oid string, clients ...string) BillingActionInput {
	t.Helper()
	ctx := context.Background()
	o, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
	if err != nil {
		t.Fatal(err)
	}
	rev := revision(o)
	in := BillingActionInput{RequestID: "request-test-0001", Source: "copy", Message: "🌸 Mensagem da prévia\nPIX: chave", Pix: "chave", ExpectedRevision: &rev}
	for _, cid := range clients {
		doc, err := s.ClientOrderDocument(ctx, oid, cid, map[string]string{"include_payment_data": "true"})
		if err != nil {
			t.Fatal(err)
		}
		count := cents(doc, "installments")
		schedule := records(doc["installment_schedule"])
		for _, item := range records(doc["items"]) {
			allocation, _ := item["payment_allocation"].(map[string]interface{})
			a := Record(allocation)
			for n := int64(1); n <= count; n++ {
				amount := cents(a, "base_cents")
				if (n-1-cents(a, "extra_start")+count)%count < cents(a, "extra_cents") {
					amount++
				}
				value := amount
				in.Rows = append(in.Rows, BillingLineInput{ClientID: cid, ItemID: str(item, "id"), Installment: n, Amount: &value, DueDate: str(schedule[n-1], "due_date")})
			}
		}
	}
	return in
}

func finishBilling(t *testing.T, s Service, oid string, in BillingActionInput) (Record, error) {
	t.Helper()
	for attempt := 0; attempt < 20000; attempt++ {
		result, err := s.RecordBillingAction(context.Background(), oid, in, "admin")
		if err != nil || str(result, "status") == "complete" {
			return result, err
		}
	}
	return nil, fmt.Errorf("billing did not complete")
}

func TestBillingKeysAndContactsPersistWithoutReplacingCustomerPhone(t *testing.T) {
	ctx := context.Background()
	s, _, maria, _ := printFixture(t)
	key, err := s.SaveBillingKey(ctx, BillingKeyInput{Label: "PIX da loja", Kind: "cnpj", Value: "12.345.678/0001-90"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.SaveBillingKey(ctx, BillingKeyInput{Label: "Mesmo CNPJ", Kind: "cnpj", Value: "12345678000190"}, "admin")
	if err != nil || str(key, "id") != str(again, "id") {
		t.Fatal(again, err)
	}
	keys, err := s.BillingKeys(ctx)
	if err != nil || len(records(keys["items"])) != 1 {
		t.Fatal(keys, err)
	}
	c, _ := s.DB.Get(ctx, s.Customers, "CLIENT#"+maria, "META")
	c["phone"] = "(31) 99999-9999"
	if err = s.DB.Put(ctx, s.Customers, c, false); err != nil {
		t.Fatal(err)
	}
	rev := revision(c)
	contacts, err := s.SaveBillingContact(ctx, maria, BillingContactInput{Label: "Outro celular", Phone: "(11) 98888-7777", ExpectedRevision: &rev}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if len(records(contacts["items"])) != 2 || str(records(contacts["items"])[1], "phone") != "5511988887777" {
		t.Fatal(contacts)
	}
	current, _ := s.DB.Get(ctx, s.Customers, "CLIENT#"+maria, "META")
	if str(current, "phone") != "(31) 99999-9999" {
		t.Fatal("overwrote primary phone")
	}
	if _, err = s.SaveBillingContact(ctx, maria, BillingContactInput{Phone: "11988887777", ExpectedRevision: &rev}, "admin"); err == nil {
		t.Fatal("accepted stale revision")
	}
	if _, err = s.SaveBillingKey(ctx, BillingKeyInput{Label: "x", Kind: "pix", Value: "bad\nkey"}, "admin"); err == nil {
		t.Fatal("accepted key control characters")
	}
}

func TestBillingActionPublishesEverySelectedLineAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	s, oid, maria, joana := printFixture(t)
	in := billingInput(t, s, oid, maria, joana)
	in.Rows = []BillingLineInput{in.Rows[0], in.Rows[len(in.Rows)-1]}
	before, _ := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
	saved, err := finishBilling(t, s, oid, in)
	if err != nil {
		t.Fatal(err)
	}
	if str(saved, "status") != "complete" || cents(saved, "row_count") != 2 || str(saved, "recorded_at") == "" {
		t.Fatal(saved)
	}
	again, err := s.RecordBillingAction(ctx, oid, in, "admin")
	if err != nil || str(saved, "recorded_at") != str(again, "recorded_at") {
		t.Fatal(again, err)
	}
	var lines []Record
	cursor := ""
	for {
		page, err := s.BillingRecords(ctx, oid, map[string]string{"cursor": cursor}, 1)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, records(page["items"])...)
		cursor = str(page, "next_cursor")
		if cursor == "" {
			break
		}
	}
	if len(lines) != 2 {
		t.Fatal(lines)
	}
	for _, line := range lines {
		if str(line, "event_id") != in.RequestID || str(line, "source") != "copy" {
			t.Fatal(line)
		}
	}
	detail, err := s.BillingAction(ctx, oid, in.RequestID)
	if err != nil || str(detail, "message") != in.Message || str(detail, "pix") != in.Pix {
		t.Fatal(detail, err)
	}
	after, _ := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
	if revision(before) != revision(after) {
		t.Fatal("billing action altered order/pricing revision")
	}
	in.Message = "Different message"
	if _, err = s.RecordBillingAction(ctx, oid, in, "admin"); err == nil {
		t.Fatal("reused request ID for different message")
	}
	if _, err = s.BillingAction(ctx, "another-order", in.RequestID); err == nil {
		t.Fatal("exposed another order's action")
	}
}

func TestBillingRejectsForeignDuplicateStaleOrForgedRows(t *testing.T) {
	ctx := context.Background()
	s, oid, cid, other := printFixture(t)
	valid := billingInput(t, s, oid, cid)
	cases := map[string]func(*BillingActionInput){
		"foreign client":    func(in *BillingActionInput) { in.Rows[0].ClientID = other },
		"foreign unit":      func(in *BillingActionInput) { in.Rows[0].ItemID = "missing" },
		"duplicate":         func(in *BillingActionInput) { in.Rows = append(in.Rows, in.Rows[0]) },
		"forged price":      func(in *BillingActionInput) { v := int64(1); in.Rows[0].Amount = &v },
		"wrong date":        func(in *BillingActionInput) { in.Rows[0].DueDate = "2027-12-31" },
		"wrong installment": func(in *BillingActionInput) { in.Rows[0].Installment = 361 },
		"stale order":       func(in *BillingActionInput) { v := int64(-1); in.ExpectedRevision = &v },
		"foreign recipient": func(in *BillingActionInput) { in.RecipientID = other },
		"invalid whatsapp":  func(in *BillingActionInput) { in.Source = "whatsapp"; in.Phone = "123" },
	}
	for name, modify := range cases {
		t.Run(name, func(t *testing.T) {
			in := valid
			in.Rows = append([]BillingLineInput{}, valid.Rows...)
			modify(&in)
			if _, err := s.RecordBillingAction(ctx, oid, in, "admin"); err == nil {
				t.Fatal("accepted invalid action")
			}
		})
	}
	history, err := s.BillingActions(ctx, oid, nil, 100)
	if err != nil || len(records(history["items"])) != 0 {
		t.Fatal(history, err)
	}
}

type billingFailStore struct {
	Store
	fail bool
}

func (s *billingFailStore) BatchPut(ctx context.Context, table string, rows []Record) error {
	if s.fail {
		s.fail = false
		if len(rows) > 0 {
			_ = s.Store.BatchPut(ctx, table, rows[:1])
		}
		return fmt.Errorf("injected snapshot failure")
	}
	return s.Store.BatchPut(ctx, table, rows)
}

func TestBillingPartialSnapshotsRemainInvisibleAndRetryCompletesOnce(t *testing.T) {
	ctx := context.Background()
	s, oid, cid, _ := printFixture(t)
	in := billingInput(t, s, oid, cid)
	s.DB = &billingFailStore{Store: s.DB, fail: true}
	if _, err := s.RecordBillingAction(ctx, oid, in, "admin"); err == nil {
		t.Fatal("expected storage failure")
	}
	page, err := s.BillingRecords(ctx, oid, nil, 100)
	if err != nil || len(records(page["items"])) != 0 {
		t.Fatal("published partial rows", page, err)
	}
	if _, err = s.BillingAction(ctx, oid, in.RequestID); err == nil {
		t.Fatal("exposed pending snapshot")
	}
	if _, err = s.RecordBillingAction(ctx, oid, in, "admin"); err != nil {
		t.Fatal(err)
	}
	history, err := s.BillingActions(ctx, oid, nil, 100)
	if err != nil || len(records(history["items"])) != 1 {
		t.Fatal(history, err)
	}
}

func TestBillingLargeSelectionAndUnicodeMessageAreNotTruncated(t *testing.T) {
	ctx := context.Background()
	s, oid, cid, _ := printFixture(t)
	if _, err := s.SaveReceiptSettings(ctx, oid, cid, Record{"installments": 360, "expected_revision": 0}, "admin"); err != nil {
		t.Fatal(err)
	}
	in := billingInput(t, s, oid, cid)
	in.Message = strings.Repeat("🌸 Olá!\n", 30000)
	if len(in.Rows) <= 100 {
		t.Fatal("fixture too small")
	}
	saved, err := finishBilling(t, s, oid, in)
	if err != nil {
		t.Fatal(err)
	}
	if cents(saved, "row_count") != int64(len(in.Rows)) || cents(saved, "message_chunks") < 2 {
		t.Fatal(saved)
	}
	detail, err := s.BillingAction(ctx, oid, in.RequestID)
	if err != nil || str(detail, "message") != in.Message {
		t.Fatal("unicode message corrupted", err)
	}
	count := 0
	cursor := ""
	for {
		page, err := s.BillingRecords(ctx, oid, map[string]string{"cursor": cursor}, 37)
		if err != nil {
			t.Fatal(err)
		}
		count += len(records(page["items"]))
		cursor = str(page, "next_cursor")
		if cursor == "" {
			break
		}
	}
	if count != len(in.Rows) {
		t.Fatalf("got %d of %d lines", count, len(in.Rows))
	}
}

func TestBillingRoutesRequireAuthenticationAndStrictJSON(t *testing.T) {
	ctx := context.Background()
	s, oid, cid, _ := printFixture(t)
	for _, path := range []string{"/orders-manual/billing/pix-keys", "/customers-manual/" + cid + "/whatsapp-contacts", "/orders-manual/" + oid + "/billing-records", "/orders-manual/" + oid + "/billing-actions"} {
		if response := Serve(ctx, s, events.APIGatewayProxyRequest{HTTPMethod: "GET", Path: path}, ""); response.StatusCode != 401 {
			t.Fatal(path, response)
		}
	}
	r := Serve(ctx, s, events.APIGatewayProxyRequest{HTTPMethod: "POST", Path: "/orders-manual/billing/pix-keys", Body: `{"label":"Loja","kind":"pix","value":"chave","admin":true}`}, "admin")
	if r.StatusCode != 400 {
		t.Fatal(r)
	}
	in := billingInput(t, s, oid, cid)
	in.Source = "whatsapp"
	in.Phone = "+55 (31) 99999-9999"
	body, _ := json.Marshal(in)
	r = Serve(ctx, s, events.APIGatewayProxyRequest{HTTPMethod: "POST", Path: "/orders-manual/" + oid + "/billing-actions", Body: string(body)}, "admin")
	if r.StatusCode != 200 {
		t.Fatal(r)
	}
	list, _ := s.BillingActions(ctx, oid, nil, 100)
	if len(records(list["items"])) != 1 {
		t.Fatal(list)
	}
}

func TestBillingPhoneNormalization(t *testing.T) {
	for input, want := range map[string]string{"(31) 99999-9999": "5531999999999", "+55 31 99999-9999": "5531999999999", "005531999999999": "5531999999999", "+1 202 555 0100": "12025550100", "(55) 99999-9999": "5555999999999"} {
		got, err := billingPhone(input)
		if err != nil || got != want {
			t.Fatal(input, got, err)
		}
	}
	for _, input := range []string{"123", "https://evil.test", "+01234567890", "abc11999999999"} {
		if _, err := billingPhone(input); err == nil {
			t.Fatal("accepted", input)
		}
	}
}

func TestBillingContactsSurviveCustomerMerge(t *testing.T) {
	ctx := context.Background()
	s, _, _, target, source := mergeFixture(t, 2)
	c, _ := s.DB.Get(ctx, s.Customers, "CLIENT#"+source, "META")
	rev := revision(c)
	if _, err := s.SaveBillingContact(ctx, source, BillingContactInput{Label: "Contato da origem", Phone: "31988887777", ExpectedRevision: &rev}, "admin"); err != nil {
		t.Fatal(err)
	}
	finishMerge(t, s, startMerge(t, s, target, source, nil))
	contacts, err := s.BillingContacts(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, contact := range records(contacts["items"]) {
		if str(contact, "phone") == "5531988887777" {
			found = true
			if str(contact, "client_id") != target {
				t.Fatal(contact)
			}
		}
	}
	if !found {
		t.Fatal("contact lost after merge", contacts)
	}
}

func TestBillingCheckpointsResumeWithoutPublishingPartialClientsOrDoubleCounting(t *testing.T) {
	ctx := context.Background()
	s, oid, first, second := printFixture(t)
	in := billingInput(t, s, oid, first, second)
	initial, err := s.RecordBillingAction(ctx, oid, in, "admin")
	if err != nil || str(initial, "status") != "pending" || cents(initial, "position") == 0 {
		t.Fatal(initial, err)
	}
	page, err := s.BillingRecords(ctx, oid, nil, 100)
	if err != nil || len(records(page["items"])) != 0 {
		t.Fatal("published partial customer", page, err)
	}
	s.DB = &billingFailStore{Store: s.DB, fail: true}
	if _, err = s.RecordBillingAction(ctx, oid, in, "admin"); err == nil {
		t.Fatal("expected interrupted batch")
	}
	completed, err := finishBilling(t, s, oid, in)
	if err != nil {
		t.Fatal(err)
	}
	var total int64
	for _, line := range in.Rows {
		total += *line.Amount
	}
	if cents(completed, "total_cents") != total || cents(completed, "position") != int64(len(in.Rows)) {
		t.Fatal("resumed total differs", completed)
	}
	changed := in
	changed.Pix = "a different key"
	if _, err = s.RecordBillingAction(ctx, oid, changed, "admin"); err == nil {
		t.Fatal("changed immutable action")
	}
	if _, err = s.RecordBillingAction(ctx, oid, in, "other-admin"); err == nil {
		t.Fatal("reused another administrator's action")
	}
}
