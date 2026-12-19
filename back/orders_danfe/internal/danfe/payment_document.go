package danfe

import (
	"context"
	"fmt"
	"strings"
)

// Resolve product brands in the item's own collection. Never choose another
// brand just because it has the same product code. Cache repeated units.
type paymentBrandResolver struct {
	s        Service
	products map[string]string
	brands   map[string]string
}

func (r *paymentBrandResolver) name(ctx context.Context, item Record) (string, error) {
	code, collection := str(item, "code"), str(item, "collection_key")
	cacheKey := collection + "#" + code + "#" + str(item, "brand")
	if name, ok := r.products[cacheKey]; ok {
		return name, nil
	}
	products, err := all(ctx, r.s.DB, r.s.Products, "product-id", code, "")
	if err != nil {
		return "", err
	}
	key := ""
	for _, p := range products {
		if str(p, "entity_type") != "product" || str(p, "collection_key") != collection {
			continue
		}
		brand := str(p, "brand_key")
		if brand == "" {
			brand = str(p, "brand")
		}
		if brand == "" {
			continue
		}
		if expected := str(item, "brand"); expected != "" && brand != expected {
			continue
		}
		if key != "" && key != brand {
			r.products[cacheKey] = ""
			return "", nil
		}
		key = brand
	}
	name := ""
	if key != "" {
		var ok bool
		name, ok = r.brands[key]
		if !ok {
			brand, err := r.s.DB.Get(ctx, r.s.Products, "BRAND#"+key, "")
			if err != nil {
				return "", err
			}
			name = strings.TrimSpace(str(brand, "name"))
			r.brands[key] = name
		}
	}
	r.products[cacheKey] = name
	return name, nil
}

// Compact allocation avoids transmitting one JSON record per installment.
// Each item gets floor(sale/count) cents per installment, then one extra cent
// in `extra_cents` consecutive slots starting at `extra_start` (wrapping).
// Rotating the start preserves both each item's total and the existing order
// installment totals, including cases such as two 1-cent items in 3 payments.
func addPaymentAllocations(doc Record) error {
	count := cents(doc, "installments")
	schedule := records(doc["installment_schedule"])
	if count < 1 || count > 360 || int64(len(schedule)) != count {
		return fmt.Errorf("cronograma de parcelas inválido")
	}
	items := records(doc["items"])
	totals := make([]int64, count)
	var cursor, total int64
	for _, item := range items {
		sale := cents(item, "sale_price_cents")
		if sale < 0 {
			return fmt.Errorf("valor de venda inválido")
		}
		base, extra := sale/count, sale%count
		item["payment_allocation"] = Record{"base_cents": base, "extra_cents": extra, "extra_start": cursor}
		for n := int64(0); n < count; n++ {
			amount := base
			if (n-cursor+count)%count < extra {
				amount++
			}
			totals[n] += amount
		}
		cursor = (cursor + extra) % count
		total += sale
	}
	if total != cents(doc, "total_sale_price_cents") {
		return fmt.Errorf("itens e total da exportação divergentes")
	}
	for index, row := range schedule {
		if totals[index] != cents(row, "amount_cents") {
			return fmt.Errorf("parcelas e total do pedido divergentes")
		}
	}
	doc["items"] = items
	doc["payment_data_included"] = true
	return nil
}
