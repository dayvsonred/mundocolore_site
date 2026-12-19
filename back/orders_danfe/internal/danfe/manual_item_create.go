package danfe

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

type ManualItemCreateRequest struct {
	Code         string   `json:"code"`
	Color        string   `json:"color"`
	Size         string   `json:"size"`
	Description  string   `json:"description"`
	Barcode      string   `json:"barcode"`
	Notes        string   `json:"notes"`
	Quantity     int64    `json:"quantity"`
	ValueCents   int64    `json:"value_cents"`
	UseCSVPrice  bool     `json:"use_csv_price"`
	PriceMode    string   `json:"price_mode"`
	CostCents    *int64   `json:"cost_price_cents"`
	Spread       *float64 `json:"spread_percent"`
	DryRun       bool     `json:"dry_run"`
	PreviewToken string   `json:"preview_token"`
	RequestID    string   `json:"request_id"`
}

func (s Service) AddManualItems(ctx context.Context, oid, cid string, in ManualItemCreateRequest, user string) (Record, error) {
	if user == "" || len(in.RequestID) < 8 || len(in.RequestID) > 80 {
		return nil, fmt.Errorf("usuário e identificador da inclusão obrigatórios")
	}
	if in.Quantity < 1 || in.Quantity > 80 {
		return nil, fmt.Errorf("informe entre 1 e 80 unidades por inclusão")
	}
	if in.ValueCents < 0 || in.ValueCents > 100000000000 {
		return nil, fmt.Errorf("valor da planilha inválido")
	}
	for label, value := range map[string]string{"roupa": in.Code, "cor": in.Color, "tamanho": in.Size} {
		if _, err := cleanManualText(value, label, 200, true); err != nil {
			return nil, err
		}
		if strings.Contains(value, "#") {
			return nil, fmt.Errorf("%s não pode conter #", label)
		}
	}
	description, err := cleanManualText(in.Description, "descrição", 500, false)
	if err != nil {
		return nil, err
	}
	notes, err := cleanManualText(in.Notes, "observações", 2000, false)
	if err != nil {
		return nil, err
	}
	if in.Barcode != "" && !validEAN(in.Barcode) {
		return nil, fmt.Errorf("código de barras EAN inválido")
	}
	if in.PriceMode != "automatic" && in.PriceMode != "manual" {
		return nil, fmt.Errorf("modo de preço inválido")
	}
	if in.PriceMode == "manual" && (in.CostCents == nil || *in.CostCents < 0 || *in.CostCents > 100000000000 || in.Spread == nil) {
		return nil, fmt.Errorf("informe custo e spread manuais válidos")
	}
	if in.PriceMode == "automatic" && (in.CostCents != nil || in.Spread != nil) {
		return nil, fmt.Errorf("o modo automático não aceita custo ou spread manual")
	}
	if _, err = spreadBPS(in.SpreadValue()); err != nil {
		return nil, err
	}
	id := digest([]byte(user + "#manual-item#" + oid + "#" + cid + "#" + in.RequestID))
	input := in
	input.DryRun = false
	input.PreviewToken = ""
	b, _ := json.Marshal(input)
	inputHash := digest(b)
	previous, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "IMPORT#"+id)
	if err != nil {
		return nil, err
	}
	if previous != nil {
		if str(previous, "input_hash") != inputHash {
			return nil, ErrConflict
		}
		return Record{"already_created": true, "item_count": in.Quantity}, nil
	}
	c, err := s.DB.Get(ctx, s.Customers, "CLIENT#"+cid, "META")
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, fmt.Errorf("cliente não encontrado")
	}
	if err = operationAvailable(c); err != nil {
		return nil, err
	}
	o, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
	if err != nil {
		return nil, err
	}
	if o == nil {
		return nil, fmt.Errorf("pedido não encontrado")
	}
	if err = operationAvailable(o); err != nil {
		return nil, err
	}
	r := record("ORDER#"+oid, "ITEM#"+id+"#000001", "manual_item")
	merge(r, collectionFields(o))
	merge(r, Record{"id": id + "-000001", "import_id": id, "line": 1, "order_id": oid, "order_name": str(o, "name"), "client_id": cid, "client_name": str(c, "name"), "original_client": str(c, "name"), "code": normalized(in.Code), "color": normalized(in.Color), "size": normalizedSize(in.Size), "description": description, "barcode": in.Barcode, "notes": notes, "source": "manual_entry", "quantity": 1, "value_cents": in.ValueCents, "use_csv_price": in.UseCSVPrice, "price_mode": in.PriceMode, "bipado": false, "revision": 1, "created_by": user, "g2pk": "CLIENT#" + cid})
	if in.PriceMode == "manual" {
		r["manual_cost_price_cents"] = *in.CostCents
		r["manual_spread_percent"] = *in.Spread
	}
	priced, err := s.prices(ctx).manual(r)
	if err != nil {
		return nil, err
	}
	previewBytes, _ := json.Marshal(Record{"cost": priced["cost_price_cents"], "sale": priced["sale_price_cents"], "spread": priced["spread_percent"], "invoice": priced["price_invoice_key"], "order_revision": revision(o), "customer_revision": revision(c), "input": inputHash})
	token := digest(previewBytes)
	if in.DryRun {
		return Record{"item": priced, "item_count": in.Quantity, "total_sale_price_cents": cents(priced, "sale_price_cents") * in.Quantity, "preview_token": token}, nil
	}
	if in.PreviewToken == "" || in.PreviewToken != token {
		return nil, fmt.Errorf("dados ou preços alterados; confira a inclusão novamente: %w", ErrConflict)
	}
	batch := record("ORDER#"+oid, "IMPORT#"+id, "manual_entry_batch")
	merge(batch, Record{"id": id, "order_id": oid, "filename": "Inclusão manual", "source": "manual_entry", "status": "complete", "row_count": in.Quantity, "client_count": 1, "created_by": user, "input_hash": inputHash})
	changes := []Change{{Table: s.Orders, Item: batch, Create: true}}
	if in.Barcode != "" {
		link := record("EAN#"+in.Barcode, oid+"#"+id, "manual_barcode")
		link["order_id"], link["import_id"] = oid, id
		changes = append(changes, Change{Table: s.Orders, Item: link, Create: true})
	}
	for index := int64(1); index <= in.Quantity; index++ {
		unit := merge(Record{}, r)
		suffix := fmt.Sprintf("%06d", index)
		unit["sk"] = "ITEM#" + id + "#" + suffix
		unit["id"] = id + "-" + suffix
		unit["line"] = index
		unit["g2sk"] = oid + "#" + id + "#" + suffix
		unit["g3pk"] = "VARIANT#" + str(o, "collection_key") + "#" + variant(str(r, "code"), str(r, "size"), str(r, "color"))
		unit["g3sk"] = unit["g2sk"]
		for _, field := range []string{"cost_price_cents", "sale_price_cents", "spread_percent", "price_source"} {
			unit[field] = priced[field]
		}
		changes = append(changes, Change{Table: s.Orders, Item: unit, Create: true})
	}
	old := revision(o)
	o["revision"] = old + 1
	o["items_revision"] = cents(o, "items_revision") + 1
	o["items_updated_at"] = now()
	clientRevision := revision(c)
	c["revision"] = clientRevision + 1
	orderIDs, err := s.trackedCustomerOrders(ctx, c)
	if err != nil {
		return nil, err
	}
	c["order_ids"] = uniqueStrings(append(orderIDs, oid))
	c["order_ids_complete"] = true
	changes = append(changes, Change{Table: s.Orders, Item: o, Revision: old}, Change{Table: s.Customers, Item: c, Revision: clientRevision}, s.logChange("manual_items_added", id, user, Record{"order_id": oid, "client_id": cid, "quantity": in.Quantity, "price_mode": in.PriceMode}))
	if err = s.DB.Atomic(ctx, changes); err != nil {
		return nil, err
	}
	return Record{"item_count": in.Quantity, "already_created": false}, nil
}
func (in ManualItemCreateRequest) SpreadValue() float64 {
	if in.Spread == nil {
		return 0
	}
	return *in.Spread
}

// Barcode references live in a base-table partition, avoiding a new global
// index. Resolve current units so merges and edits are visible immediately.
func (s Service) manualBarcodeMatches(ctx context.Context, ean string, q map[string]string, clients map[string]Record, seen map[string]bool, prices *pricing) ([]Record, error) {
	links, err := all(ctx, s.DB, s.Orders, "", "EAN#"+ean, "")
	if err != nil {
		return nil, err
	}
	products := []Record{}
	for _, link := range links {
		rows, err := all(ctx, s.DB, s.Orders, "", "ORDER#"+str(link, "order_id"), "ITEM#"+str(link, "import_id")+"#")
		if err != nil {
			return nil, err
		}
		rows, err = s.committed(ctx, rows)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if str(r, "barcode") != ean || !matches(r, q) || seen[str(r, "id")] {
				continue
			}
			priced, err := prices.manual(r)
			if err != nil {
				return nil, err
			}
			cid := str(r, "client_id")
			found := clients[cid]
			if found == nil {
				c, err := s.activeCustomer(ctx, cid)
				if err != nil {
					return nil, err
				}
				found = Record{"client": public(c), "items": []Record{}, "quantity": 0}
				clients[cid] = found
			}
			found["items"] = append(found["items"].([]Record), priced)
			found["quantity"] = found["quantity"].(int) + 1
			seen[str(r, "id")] = true
		}
		if len(rows) > 0 {
			p := public(rows[0])
			p["cEAN"] = ean
			products = append(products, p)
		}
	}
	return products, nil
}
