package danfe

import (
	"context"
	"fmt"
	"testing"
)

func TestCustomerFiltersSearchEveryPageAndNormalizeAccentsAndPhone(t *testing.T) {
	ctx := context.Background()
	s, db, _ := setup(t)
	for n := 0; n < 65; n++ {
		r := customerRecord(fmt.Sprintf("c%03d", n), "Outro cliente", "admin")
		merge(r, Record{"phone": "(21) 98888-7777", "city": "Rio de Janeiro", "state": "RJ", "neighborhood": "Centro"})
		if n == 0 || n == 64 {
			merge(r, Record{"name": "JOSÉ SILVA", "phone": "+55 (11) 99999-1234", "city": "São Paulo", "state": "SP", "neighborhood": "Jardim América", "status": "complete"})
		}
		if err := db.Put(ctx, s.Customers, r, true); err != nil {
			t.Fatal(err)
		}
	}
	q := map[string]string{"name": "jose", "phone": "(11) 99999", "city": "sao paulo", "state": "sp", "neighborhood": "america", "status": "complete"}
	ids := map[string]bool{}
	for pages := 0; ; pages++ {
		if pages > 10 {
			t.Fatal("pagination did not terminate")
		}
		page, err := s.List(ctx, "customers-manual", q, 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range records(page["items"]) {
			if ids[str(r, "id")] {
				t.Fatal("duplicate customer")
			}
			ids[str(r, "id")] = true
		}
		q["cursor"] = str(page, "next_cursor")
		if q["cursor"] == "" {
			break
		}
		if _, err := s.List(ctx, "customers-manual", map[string]string{"cursor": q["cursor"], "name": "other"}, 1); err == nil {
			t.Fatal("cursor accepted for other filters")
		}
	}
	if len(ids) != 2 {
		t.Fatal(ids)
	}
	for _, search := range []string{"jose", "11999991234", "+55 (11) 99999-1234"} {
		page, err := s.List(ctx, "customers-manual", map[string]string{"q": search}, 100)
		if err != nil || len(records(page["items"])) != 2 {
			t.Fatal("general search failed", search, page, err)
		}
	}
	page, err := s.List(ctx, "customers-manual", nil, 100)
	if err != nil || len(records(page["items"])) != 65 {
		t.Fatal("clear filters failed", page, err)
	}
}

func TestCustomerFiltersRejectInvalidValues(t *testing.T) {
	s, _, _ := setup(t)
	for _, q := range []map[string]string{{"phone": "abc"}, {"state": "SPX"}, {"state": "1A"}, {"status": "invalid"}, {"city": "x\ny"}, {"cursor": "invalid"}} {
		if _, err := s.List(context.Background(), "customers-manual", q, 10); err == nil {
			t.Fatal("invalid filter accepted", q)
		}
	}
}
