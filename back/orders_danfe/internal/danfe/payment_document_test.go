package danfe

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

func paymentCatalog(s Service, db *memoryStore, code, collection, brand, name string) {
	db.data[s.Products+"|BRAND#"+brand+"|"] = Record{"id": "BRAND#" + brand, "entity_type": "brand", "name": name, "brand_key": brand}
	id := "product-" + collection + "-" + code
	db.data[s.Products+"|"+id+"|"] = Record{"id": id, "entity_type": "product", "product_id": code, "collection_key": collection, "brand_key": brand}
}
func allocationAmount(item Record, number, count int64) int64 {
	b, _ := json.Marshal(item["payment_allocation"])
	allocation := Record{}
	_ = json.Unmarshal(b, &allocation)
	amount := cents(allocation, "base_cents")
	if (number-cents(allocation, "extra_start")+count)%count < cents(allocation, "extra_cents") {
		amount++
	}
	return amount
}
func assertPaymentTotals(t *testing.T, doc Record) {
	t.Helper()
	items, schedule, count := records(doc["items"]), records(doc["installment_schedule"]), cents(doc, "installments")
	totals := make([]int64, count)
	for _, item := range items {
		var sum int64
		for index := int64(0); index < count; index++ {
			amount := allocationAmount(item, index, count)
			sum += amount
			totals[index] += amount
		}
		if sum != cents(item, "sale_price_cents") {
			t.Fatal("item installments do not reconcile", item, sum)
		}
	}
	var total int64
	for index, entry := range schedule {
		if totals[index] != cents(entry, "amount_cents") {
			t.Fatal("order installments do not reconcile", totals, schedule)
		}
		total += totals[index]
	}
	if total != cents(doc, "total_sale_price_cents") {
		t.Fatal(total, doc)
	}
}

func TestPaymentDocumentIsOptInReadOnlyAndResolvesRegisteredBrand(t *testing.T) {
	ctx := context.Background()
	s, db, oid, target, _ := mergeFixture(t, 2)
	paymentCatalog(s, db, "004703", "TEST#2026#summer", "TEST", "Marca cadastrada")
	if _, err := s.SaveReceiptSettings(ctx, oid, target, Record{"installments": 3, "installment_start_date": "2027-01-31", "fixed_due_day": true}, "admin"); err != nil {
		t.Fatal(err)
	}
	writes := db.writes
	ordinary, err := s.ClientOrderDocument(ctx, oid, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range records(ordinary["items"]) {
		if _, exists := item["payment_allocation"]; exists {
			t.Fatal("legacy export changed")
		}
		if _, exists := item["brand_name"]; exists {
			t.Fatal("brand lookup leaked to normal exports")
		}
	}
	doc, err := s.ClientOrderDocument(ctx, oid, target, map[string]string{"include_payment_data": "true"})
	if err != nil {
		t.Fatal(err)
	}
	if db.writes != writes || doc["payment_data_included"] != true {
		t.Fatal("payment export mutated data")
	}
	if str(records(doc["items"])[0], "brand_name") != "Marca cadastrada" {
		t.Fatal(doc)
	}
	assertPaymentTotals(t, doc)
	dates := records(doc["installment_schedule"])
	for index, want := range []string{"2027-01-31", "2027-02-28", "2027-03-31"} {
		if str(dates[index], "due_date") != want {
			t.Fatal(dates)
		}
	}
}

func TestPaymentAllocationReconcilesEveryItemAndEveryOrderInstallment(t *testing.T) {
	// Independent division of both 1-cent items would put 2 cents in payment 1;
	// the order's existing schedule instead requires 1,1,0.
	doc := Record{"installments": 3, "items": []Record{{"sale_price_cents": 1}, {"sale_price_cents": 1}}, "total_sale_price_cents": 2}
	if err := addInstallmentSchedule(doc, Record{}); err != nil {
		t.Fatal(err)
	}
	if err := addPaymentAllocations(doc); err != nil {
		t.Fatal(err)
	}
	assertPaymentTotals(t, doc)
	items := records(doc["items"])
	if allocationAmount(items[0], 0, 3) != 1 || allocationAmount(items[1], 1, 3) != 1 {
		t.Fatal(items)
	}
	random := rand.New(rand.NewSource(73))
	for example := 0; example < 250; example++ {
		count := int64(1 + random.Intn(360))
		items := []Record{}
		var sum int64
		for unit := 0; unit < 1+random.Intn(40); unit++ {
			value := int64(random.Intn(500000))
			items = append(items, Record{"sale_price_cents": value})
			sum += value
		}
		doc := Record{"installments": count, "items": items, "total_sale_price_cents": sum}
		if err := addInstallmentSchedule(doc, Record{}); err != nil {
			t.Fatal(err)
		}
		if err := addPaymentAllocations(doc); err != nil {
			t.Fatal(err)
		}
		assertPaymentTotals(t, doc)
	}
}

func TestPaymentSelectedAndFilteredDocumentsUseOnlyTheirOwnItems(t *testing.T) {
	ctx := context.Background()
	s, _, oid, _, units := editableFixture(t)
	cid := str(units[0], "client_id")
	selected, err := s.ClientSelectedOrderDocument(ctx, oid, cid, SelectedDocumentRequest{ItemIDs: []string{str(units[0], "id")}, IncludePaymentData: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(records(selected["items"])) != 1 {
		t.Fatal(selected)
	}
	assertPaymentTotals(t, selected)
	filtered, err := s.ClientOrderDocument(ctx, oid, cid, map[string]string{"include_payment_data": "true", "code": str(units[0], "code")})
	if err != nil {
		t.Fatal(err)
	}
	assertPaymentTotals(t, filtered)
	for _, item := range records(filtered["items"]) {
		if str(item, "code") != str(units[0], "code") {
			t.Fatal(item)
		}
	}
	empty, err := s.ClientOrderDocument(ctx, oid, cid, map[string]string{"include_payment_data": "true", "code": "NO-MATCH"})
	if err != nil || len(records(empty["items"])) != 0 || empty["payment_data_included"] != true {
		t.Fatal(empty, err)
	}
	assertPaymentTotals(t, empty)
}

type paymentLookupCounter struct {
	Store
	productQueries, brandReads int
}

func (c *paymentLookupCounter) Page(ctx context.Context, table, index, pk, prefix string, limit int, cursor string) ([]Record, string, error) {
	if index == "product-id" {
		c.productQueries++
	}
	return c.Store.Page(ctx, table, index, pk, prefix, limit, cursor)
}
func (c *paymentLookupCounter) Get(ctx context.Context, table, pk, sk string) (Record, error) {
	if strings.HasPrefix(pk, "BRAND#") {
		c.brandReads++
	}
	return c.Store.Get(ctx, table, pk, sk)
}

func TestPaymentBrandCannotComeFromAnotherCollectionAndLookupsAreCached(t *testing.T) {
	ctx := context.Background()
	s, db, oid, _, source := mergeFixture(t, 105)
	paymentCatalog(s, db, "004703", "OTHER#2027#winter", "OTHER", "Marca errada")
	doc, err := s.ClientOrderDocument(ctx, oid, source, map[string]string{"include_payment_data": "true"})
	if err != nil {
		t.Fatal(err)
	}
	if str(records(doc["items"])[0], "brand_name") != "" {
		t.Fatal("borrowed another collection's brand")
	}
	paymentCatalog(s, db, "004703", "TEST#2026#summer", "TEST", "Marca certa")
	counter := &paymentLookupCounter{Store: db}
	s.DB = counter
	doc, err = s.ClientOrderDocument(ctx, oid, source, map[string]string{"include_payment_data": "true"})
	if err != nil {
		t.Fatal(err)
	}
	if counter.brandReads != 1 {
		t.Fatal("brand queried per unit", counter.brandReads)
	}
	// receiptItem may query the catalog for description once; the brand query
	// is likewise once per code/collection, never once per installment or unit.
	if counter.productQueries > 2 {
		t.Fatal(counter.productQueries)
	}
	assertPaymentTotals(t, doc)
}

func TestPaymentDataPreservesManualPricesAndUndatedSchedules(t *testing.T) {
	ctx := context.Background()
	s, _, oid, cid, in := manualFixture(t)
	in.UseCSVPrice = true
	saveManual(t, s, oid, cid, in)
	doc, err := s.ClientOrderDocument(ctx, oid, cid, map[string]string{"include_payment_data": "true"})
	if err != nil {
		t.Fatal(err)
	}
	if cents(doc, "total_sale_price_cents") != 9750 {
		t.Fatal(doc)
	}
	for _, p := range records(doc["installment_schedule"]) {
		if str(p, "due_date") != "" {
			t.Fatal("invented due date", p)
		}
	}
	assertPaymentTotals(t, doc)
}

func TestPaymentDocumentRoutesUseTheSameFullAndSelectedEndpoints(t *testing.T) {
	s, _, oid, cid, _ := mergeFixture(t, 1)
	doc, err := s.ClientOrderDocument(context.Background(), oid, cid, nil)
	if err != nil {
		t.Fatal(err)
	}
	id := str(records(doc["items"])[0], "id")
	path := fmt.Sprintf("/orders-manual/%s/clients/%s/document", oid, cid)
	for _, req := range []events.APIGatewayProxyRequest{{HTTPMethod: "GET", Path: path, QueryStringParameters: map[string]string{"include_payment_data": "true"}}, {HTTPMethod: "POST", Path: path, Body: fmt.Sprintf(`{"item_ids":[%q],"include_payment_data":true}`, id)}} {
		response := Serve(context.Background(), s, req, "admin")
		if response.StatusCode != 200 {
			t.Fatal(response)
		}
		result := Record{}
		if err := json.Unmarshal([]byte(response.Body), &result); err != nil {
			t.Fatal(err)
		}
		if result["payment_data_included"] != true {
			t.Fatal(result)
		}
		assertPaymentTotals(t, result)
	}
	bad := Serve(context.Background(), s, events.APIGatewayProxyRequest{HTTPMethod: "GET", Path: path, QueryStringParameters: map[string]string{"include_payment_data": "bad"}}, "admin")
	if bad.StatusCode != 400 {
		t.Fatal(bad)
	}
}
