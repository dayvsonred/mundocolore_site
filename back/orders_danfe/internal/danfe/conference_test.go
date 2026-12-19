package danfe

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

func conferenceInput(row Record, cost, sale int64, manualCost, manualSale bool) ConferenceRowInput {
	rev := revision(row)
	return ConferenceRowInput{ID: str(row, "id"), Source: "order", Cost: &cost, Sale: &sale, ManualCost: manualCost, ManualSale: manualSale, ExpectedItemRevision: &rev}
}

func conferenceRequest(rev int64, rows ...ConferenceRowInput) ConferenceSaveRequest {
	return ConferenceSaveRequest{ExpectedRevision: &rev, RequestID: newID(), Reason: "Conferência de valores", Rows: rows}
}

func TestConferenceUpdatesOrdersExportsAndKeepsScansFiscalDataAndHistory(t *testing.T) {
	ctx := context.Background()
	s, db, oid, _, items := editableFixture(t)
	r := items[0]
	sk, _ := itemSK(str(r, "id"))
	raw := db.data[s.Orders+"|ORDER#"+oid+"|"+sk]
	raw["bipado"], raw["bipado_at"], raw["print_id"] = true, "2026-12-09T10:00:00Z", "old-print"
	v, err := s.PrintingLookup(ctx, Record{"request_id": "conference-history", "ean": "7900333550780", "kind": "order"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SelectPrinting(ctx, str(v, "id"), Record{"order_id": oid, "client_id": str(r, "client_id")}, "admin"); err != nil {
		t.Fatal(err)
	}
	preserved := map[string]Record{}
	for key, value := range db.data {
		if strings.HasPrefix(key, s.Logs+"|") || strings.HasPrefix(key, s.Invoices+"|") {
			preserved[key] = clone(value)
		}
	}
	request := conferenceRequest(0, conferenceInput(r, 1200, 2500, true, true))
	result, err := s.SaveConference(ctx, oid, request, "admin")
	if err != nil || revision(result) != 1 {
		t.Fatal(result, err)
	}
	stored, _ := db.Get(ctx, s.Orders, "ORDER#"+oid, sk)
	if stored["bipado"] != true || str(stored, "bipado_at") != "2026-12-09T10:00:00Z" || str(stored, "print_id") != "old-print" || cents(stored, "value_cents") != 99900 {
		t.Fatal("scan or original CSV changed", stored)
	}
	priced, err := s.prices(ctx).manual(stored)
	if err != nil || cents(priced, "cost_price_cents") != 1200 || cents(priced, "sale_price_cents") != 2500 || priced["manual_sale"] != true {
		t.Fatal("order did not use overrides", priced, err)
	}
	doc, err := s.ClientOrderDocument(ctx, oid, str(r, "client_id"), nil)
	if err != nil || cents(doc, "total_sale_price_cents") != 3800 {
		t.Fatal("export disagrees with live prices", doc, err)
	}
	for key, old := range preserved {
		if !reflect.DeepEqual(old, db.data[key]) {
			t.Fatal("fiscal data or a historical print snapshot changed", key)
		}
	}
	auditCount := 0
	for _, row := range db.data {
		if str(row, "event") == "manual_conference_saved" {
			auditCount++
			line := records(row["rows"])[0]
			before := line["before"].(map[string]interface{})
			if before["sale_price_cents"] != float64(1300) || str(row, "created_by") != "admin" {
				t.Fatal("missing original price in audit", row)
			}
		}
	}
	if auditCount != 1 {
		t.Fatal("missing audit")
	}
	order, _ := db.Get(ctx, s.Orders, "ORDER#"+oid, "META")
	if cents(order, "pricing_revision") != 1 {
		t.Fatal("old print preparations were not invalidated", order)
	}
}

func TestConferenceCSVZeroCostAndRestoringAutomaticPricing(t *testing.T) {
	ctx := context.Background()
	s, db, oid, _, items := editableFixture(t)
	r := items[0]
	sk, _ := itemSK(str(r, "id"))
	raw := db.data[s.Orders+"|ORDER#"+oid+"|"+sk]
	raw["use_csv_price"], raw["value_cents"] = true, 2000
	input := conferenceInput(r, 0, 2600, true, false)
	if _, err := s.SaveConference(ctx, oid, conferenceRequest(0, input), "admin"); err != nil {
		t.Fatal(err)
	}
	stored, _ := db.Get(ctx, s.Orders, "ORDER#"+oid, sk)
	priced, err := s.prices(ctx).manual(stored)
	if err != nil || cents(priced, "cost_price_cents") != 0 || cents(priced, "sale_price_cents") != 2600 || cents(priced, "sale_base_cents") != 2000 {
		t.Fatal("cost override bypassed CSV sales base", priced, err)
	}
	// Clearing both flags restores the XML cost and the unchanged CSV sales base.
	if _, err = s.SaveConference(ctx, oid, conferenceRequest(1, conferenceInput(stored, 1000, 2600, false, false)), "admin"); err != nil {
		t.Fatal(err)
	}
	stored, _ = db.Get(ctx, s.Orders, "ORDER#"+oid, sk)
	if _, exists := stored["conference_cost_override_cents"]; exists {
		t.Fatal("automatic cost not restored")
	}
	priced, err = s.prices(ctx).manual(stored)
	if err != nil || cents(priced, "cost_price_cents") != 1000 || cents(priced, "sale_price_cents") != 2600 {
		t.Fatal(priced, err)
	}
	// Without CSV pricing the adjusted cost is the automatic sale base.
	stored["use_csv_price"] = false
	db.data[s.Orders+"|ORDER#"+oid+"|"+sk] = stored
	if _, err = s.SaveConference(ctx, oid, conferenceRequest(2, conferenceInput(stored, 1234, 1604, true, false)), "admin"); err != nil {
		t.Fatal(err)
	}
}

func TestConferenceRejectsStaleForeignReservedOrRepricedUnitsAtomically(t *testing.T) {
	for _, scenario := range []string{"stale-item", "stale-conference", "foreign-item", "reservation", "changed-spread", "duplicate", "negative", "missing-cost", "missing-version", "merge-lock"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			s, db, oid, k, items := editableFixture(t)
			input := conferenceInput(items[0], 1500, 1950, true, false)
			request := conferenceRequest(0, input)
			sk, _ := itemSK(input.ID)
			raw := db.data[s.Orders+"|ORDER#"+oid+"|"+sk]
			switch scenario {
			case "stale-item":
				raw["revision"] = 10
			case "stale-conference":
				*request.ExpectedRevision = 5
			case "foreign-item":
				raw["order_id"] = "other-order"
			case "reservation":
				raw["reservation_id"] = "pending-print"
			case "changed-spread":
				request.Rows[0] = conferenceInput(items[0], 1000, 1300, false, false)
				for _, invoice := range db.data {
					if str(invoice, "collection_key") == k && str(invoice, "sk") == "META" && strings.HasPrefix(str(invoice, "pk"), "NFE#") {
						invoice["spread_percent"] = 40
					}
				}
			case "duplicate":
				request.Rows = append(request.Rows, input)
			case "negative":
				*request.Rows[0].Cost = -1
			case "missing-cost":
				request.Rows[0].Cost = nil
			case "missing-version":
				request.Rows[0].ExpectedItemRevision = nil
			case "merge-lock":
				db.data[s.Orders+"|ORDER#"+oid+"|META"]["merge_operation_id"] = "merge-running"
			}
			writes := db.writes
			if _, err := s.SaveConference(ctx, oid, request, "admin"); err == nil {
				t.Fatal("invalid adjustment accepted")
			}
			if db.writes != writes {
				t.Fatal("rejected batch changed data")
			}
		})
	}
}

func TestConferenceSaveIsIdempotentAndFailurePublishesNothing(t *testing.T) {
	ctx := context.Background()
	s, db, oid, _, items := editableFixture(t)
	request := conferenceRequest(0, conferenceInput(items[0], 1000, 0, false, true))
	db.failAfter = db.writes + 2
	if _, err := s.SaveConference(ctx, oid, request, "admin"); err == nil {
		t.Fatal("injected failure was ignored")
	}
	meta, _ := db.Get(ctx, s.Orders, "CONFERENCE#"+oid, "META")
	if meta != nil {
		t.Fatal("failed transaction published metadata")
	}
	db.failAfter = 0
	first, err := s.SaveConference(ctx, oid, request, "admin")
	if err != nil {
		t.Fatal(err)
	}
	writes := db.writes
	second, err := s.SaveConference(ctx, oid, request, "admin")
	if err != nil || db.writes != writes || !reflect.DeepEqual(first, second) {
		t.Fatal("retry was not idempotent", first, second, err)
	}
	*request.Rows[0].Sale = 3000
	if _, err = s.SaveConference(ctx, oid, request, "admin"); !errors.Is(err, ErrConflict) {
		t.Fatal("same request identifier accepted different prices", err)
	}
}

func TestConferencePagesEveryUnitAndRejectsConcurrentChanges(t *testing.T) {
	ctx := context.Background()
	s, db, oid, _, items := editableFixture(t)
	first, err := s.Conference(ctx, oid, nil, 1)
	if err != nil || str(first, "next_cursor") == "" {
		t.Fatal(first, err)
	}
	seen, cursor := map[string]bool{}, ""
	for {
		page, err := s.Conference(ctx, oid, map[string]string{"cursor": cursor}, 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range records(page["items"]) {
			if seen[str(row, "id")] {
				t.Fatal("repeated unit lost its identity")
			}
			seen[str(row, "id")] = true
		}
		cursor = str(page, "next_cursor")
		if cursor == "" {
			break
		}
	}
	if len(seen) != 3 {
		t.Fatal("not every original unit was returned", seen)
	}
	if _, err = s.SaveConference(ctx, oid, conferenceRequest(0, conferenceInput(items[0], 1000, 2500, false, true)), "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Conference(ctx, oid, map[string]string{"cursor": str(first, "next_cursor")}, 1); !errors.Is(err, ErrConflict) {
		t.Fatal("mixed versions allowed during pagination", err)
	}
	page, err := s.Conference(ctx, oid, nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range records(page["items"]) {
		if str(row, "id") == str(items[0], "id") {
			found = true
			if row["snapshot_saved"] != true || cents(row, "sale_price_cents") != 2500 || row["manual_sale"] != true {
				t.Fatal("saved row disagrees with order", row)
			}
		}
	}
	if !found {
		t.Fatal("saved row not found")
	}
	// Physical checking outside the conference must also invalidate its cursor.
	page, _ = s.Conference(ctx, oid, nil, 1)
	db.data[s.Orders+"|ORDER#"+oid+"|META"]["revision"] = int64(100)
	if _, err = s.Conference(ctx, oid, map[string]string{"cursor": str(page, "next_cursor")}, 1); !errors.Is(err, ErrConflict) {
		t.Fatal("order change between pages accepted", err)
	}
}

func TestConferenceHTTPRejectsUnknownFieldsAndUnauthenticatedWrites(t *testing.T) {
	ctx := context.Background()
	s, db, oid, _, items := editableFixture(t)
	request := conferenceRequest(0, conferenceInput(items[0], 1000, 1300, false, false))
	body, _ := json.Marshal(request)
	path := "/orders-manual/" + oid + "/conference"
	if response := Serve(ctx, s, events.APIGatewayProxyRequest{HTTPMethod: "PATCH", Path: path, Body: string(body)}, ""); response.StatusCode == 200 {
		t.Fatal("unauthenticated write accepted")
	}
	unknown := strings.TrimSuffix(string(body), "}") + `,"bipado":true}`
	if response := Serve(ctx, s, events.APIGatewayProxyRequest{HTTPMethod: "PATCH", Path: path, Body: unknown}, "admin"); response.StatusCode != 400 {
		t.Fatal(response)
	}
	writes := db.writes
	response := Serve(ctx, s, events.APIGatewayProxyRequest{HTTPMethod: "GET", Path: path}, "admin")
	if response.StatusCode != 200 || db.writes != writes {
		t.Fatal("read changed the order", response)
	}
}

func TestConferenceMaximumBatchFitsOneTransaction(t *testing.T) {
	ctx := context.Background()
	s, db, collection := setup(t)
	s.Logs = "logs"
	db.data["products|COLLECTION#"+collection+"|"]["spread_default_percent"] = 30
	o, err := s.CreateOrder(ctx, "Lote completo", collection, "admin")
	if err != nil {
		t.Fatal(err)
	}
	oid := str(o, "id")
	csv := "COD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE\n" + strings.Repeat("123;Azul;P;10;Maria\n", 45)
	if _, err = s.ImportCSV(ctx, fileRequest([]byte(csv), collection, oid), "admin"); err != nil {
		t.Fatal(err)
	}
	page, err := s.Conference(ctx, oid, nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	inputs := []ConferenceRowInput{}
	for _, row := range records(page["items"]) {
		inputs = append(inputs, conferenceInput(row, 500, 650, true, false))
	}
	writes := db.writes
	if _, err = s.SaveConference(ctx, oid, conferenceRequest(0, inputs[:41]...), "admin"); err == nil || db.writes != writes {
		t.Fatal("oversized batch accepted", err)
	}
	if _, err = s.SaveConference(ctx, oid, conferenceRequest(0, inputs[:40]...), "admin"); err != nil {
		t.Fatal(err)
	}
	if db.writes-writes != 84 {
		t.Fatal("maximum batch changed its transaction footprint", db.writes-writes)
	}
}
