package danfe

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
)

// Tracked order partitions are strongly consistent. In particular, the first
// read after a transfer must not omit units while the customer GSI catches up.
func (s Service) trackedCustomerOrders(ctx context.Context, c Record) ([]string, error) {
	ids := stringList(c["order_ids"])
	if c["order_ids_complete"] != true {
		rows, err := all(ctx, s.DB, s.Orders, "g2", "CLIENT#"+str(c, "id"), "")
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			ids = append(ids, str(r, "order_id"))
		}
	}
	ids = uniqueStrings(ids)
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	return ids, nil
}

func (s Service) baseClientItemsPage(ctx context.Context, c Record, q map[string]string, limit int) ([]Record, string, error) {
	ids, err := s.trackedCustomerOrders(ctx, c)
	if err != nil {
		return nil, "", err
	}
	if selected := q["order_id"]; selected != "" {
		matching := []string{}
		for _, id := range ids {
			if id == selected {
				matching = append(matching, id)
			}
		}
		ids = matching
	}
	filters := Record{"client_id": str(c, "id"), "orders": ids}
	for _, key := range clientFilterKeys {
		filters[key] = q[key]
	}
	b, _ := json.Marshal(filters)
	scope := digest(b)
	position := struct {
		Order  int    `json:"order"`
		Cursor string `json:"cursor"`
	}{}
	if q["cursor"] != "" {
		var outer orderItemsCursor
		b, err := base64.RawURLEncoding.DecodeString(q["cursor"])
		if err != nil || json.Unmarshal(b, &outer) != nil || outer.Scope != scope || json.Unmarshal([]byte(outer.Position), &position) != nil || position.Order < 0 || position.Order >= len(ids) {
			return nil, "", fmt.Errorf("paginação inválida; atualize a consulta")
		}
	}
	items := []Record{}
	prices := s.prices(ctx)
	for pages := 0; pages < 20 && len(items) < limit && position.Order < len(ids); pages++ {
		rows, next, err := s.DB.Page(ctx, s.Orders, "", "ORDER#"+ids[position.Order], "ITEM#", limit-len(items), position.Cursor)
		if err != nil {
			return nil, "", err
		}
		rows, err = s.committed(ctx, rows)
		if err != nil {
			return nil, "", err
		}
		for _, r := range rows {
			if str(r, "client_id") != str(c, "id") || !matches(r, q) || !itemTextMatches(r, q) {
				continue
			}
			priced, err := prices.manual(r)
			if err != nil {
				return nil, "", err
			}
			if itemPriceMatches(priced, q) {
				items = append(items, priced)
			}
		}
		position.Cursor = next
		if next == "" {
			position.Order++
		}
	}
	next := ""
	if position.Order < len(ids) {
		inner, _ := json.Marshal(position)
		b, _ := json.Marshal(orderItemsCursor{Scope: scope, Position: string(inner)})
		next = base64.RawURLEncoding.EncodeToString(b)
	}
	return items, next, nil
}

func (s Service) currentClientRows(ctx context.Context, c Record) ([]Record, error) {
	ids, err := s.trackedCustomerOrders(ctx, c)
	if err != nil {
		return nil, err
	}
	out := []Record{}
	for _, oid := range ids {
		rows, err := all(ctx, s.DB, s.Orders, "", "ORDER#"+oid, "ITEM#")
		if err != nil {
			return nil, err
		}
		rows, err = s.committed(ctx, rows)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if str(r, "client_id") == str(c, "id") {
				out = append(out, r)
			}
		}
	}
	return out, nil
}
