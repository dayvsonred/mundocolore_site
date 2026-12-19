package danfe

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
)

type ItemPricingChoice struct {
	ID               string `json:"id"`
	ExpectedRevision *int64 `json:"expected_revision"`
	UseCSVPrice      *bool  `json:"use_csv_price"`
}

type ClientPricingRequest struct {
	Items []ItemPricingChoice `json:"items"`
}

// A batch belongs to one customer/order and fits a DynamoDB transaction. Larger
// selections are sent in explicit batches; no unchecked BatchPut can lose scans.
func (s Service) SaveClientPricing(ctx context.Context, oid, cid string, in ClientPricingRequest, user string) (Record, error) {
	if user == "" || len(in.Items) == 0 || len(in.Items) > 90 {
		return nil, fmt.Errorf("informe entre 1 e 90 itens por lote e faça login")
	}
	o, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
	if err != nil {
		return nil, err
	}
	if o == nil {
		return nil, fmt.Errorf("pedido não encontrado")
	}
	changes := []Change{}
	items, audit := []Record{}, []Record{}
	seen := map[string]bool{}
	prices := s.prices(ctx)
	for _, choice := range in.Items {
		if choice.ExpectedRevision == nil || *choice.ExpectedRevision < 0 || choice.UseCSVPrice == nil || seen[choice.ID] {
			return nil, fmt.Errorf("item repetido, versão ou opção de preço inválida")
		}
		seen[choice.ID] = true
		sk, err := itemSK(choice.ID)
		if err != nil {
			return nil, err
		}
		r, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, sk)
		if err != nil {
			return nil, err
		}
		if r == nil || str(r, "id") != choice.ID || str(r, "client_id") != cid || str(r, "order_id") != oid {
			return nil, fmt.Errorf("item não pertence a este cliente e pedido")
		}
		committed, err := s.committed(ctx, []Record{r})
		if err != nil {
			return nil, err
		}
		if len(committed) != 1 {
			return nil, fmt.Errorf("aguarde a conclusão da importação")
		}
		if revision(r) != *choice.ExpectedRevision {
			return nil, fmt.Errorf("item alterado; atualize a consulta antes de salvar: %w", ErrConflict)
		}
		updated := merge(Record{}, r)
		updated["use_csv_price"] = *choice.UseCSVPrice
		priced, err := prices.manual(updated)
		if err != nil {
			return nil, err
		}
		if (r["use_csv_price"] == true) != *choice.UseCSVPrice {
			if str(r, "reservation_id") != "" {
				return nil, fmt.Errorf("resolva a impressão pendente antes de alterar os valores: %w", ErrConflict)
			}
			updated["revision"], updated["updated_at"], updated["updated_by"] = revision(r)+1, now(), user
			for _, field := range []string{"cost_price_cents", "sale_price_cents", "spread_percent", "price_source", "sale_base_cents", "sale_base_source"} {
				updated[field] = priced[field]
			}
			changes = append(changes, Change{Table: s.Orders, Item: updated, Revision: revision(r)})
			audit = append(audit, Record{"item_id": choice.ID, "before": r["use_csv_price"] == true, "after": *choice.UseCSVPrice})
			priced["revision"], priced["updated_at"], priced["updated_by"] = updated["revision"], updated["updated_at"], user
		}
		items = append(items, priced)
	}
	if len(changes) > 0 {
		old := revision(o)
		o["revision"], o["pricing_revision"], o["pricing_updated_at"] = old+1, cents(o, "pricing_revision")+1, now()
		changes = append(changes, Change{Table: s.Orders, Item: o, Revision: old},
			s.logChange("manual_pricing_updated", oid, user, Record{"order_id": oid, "client_id": cid, "choices": audit}))
		if err = s.DB.Atomic(ctx, changes); err != nil {
			return nil, err
		}
	}
	return Record{"items": items, "updated_count": len(audit)}, nil
}

var clientFilterKeys = []string{"order_id", "brand", "collection_key", "code", "color", "size", "checked", "use_csv_price", "invoice_status", "invoice_q", "cost_min_cents", "cost_max_cents", "sale_min_cents", "sale_max_cents"}

// GSI projections are eventually consistent. Reload the original units before
// filtering so a just-saved price choice or scan is visible immediately.
func (s Service) liveClientRows(ctx context.Context, cid string, rows []Record) ([]Record, error) {
	keys := []Record{}
	for _, r := range rows {
		keys = append(keys, Record{"pk": str(r, "pk"), "sk": str(r, "sk")})
	}
	current, err := s.DB.BatchGet(ctx, s.Orders, keys)
	if err != nil {
		return nil, err
	}
	byKey := map[string]Record{}
	for _, r := range current {
		byKey[str(r, "pk")+"\x00"+str(r, "sk")] = r
	}
	out := []Record{}
	for _, indexRow := range rows {
		r := byKey[str(indexRow, "pk")+"\x00"+str(indexRow, "sk")]
		if r != nil && str(r, "client_id") == cid {
			out = append(out, r)
		}
	}
	return s.committed(ctx, out)
}

func (s Service) clientItemsPage(ctx context.Context, cid string, q map[string]string, limit int) ([]Record, string, error) {
	if err := validateItemFilters(q); err != nil {
		return nil, "", err
	}
	c, err := s.DB.Get(ctx, s.Customers, "CLIENT#"+cid, "META")
	if err != nil {
		return nil, "", err
	}
	if c["order_ids_complete"] == true {
		return s.baseClientItemsPage(ctx, c, q, limit)
	}
	filters := Record{"client_id": cid}
	for _, key := range clientFilterKeys {
		filters[key] = q[key]
	}
	b, _ := json.Marshal(filters)
	scope, cursor := digest(b), ""
	if q["cursor"] != "" {
		var c orderItemsCursor
		b, err := base64.RawURLEncoding.DecodeString(q["cursor"])
		if err != nil || json.Unmarshal(b, &c) != nil || c.Scope != scope || c.Position == "" {
			return nil, "", fmt.Errorf("paginação inválida para estes filtros; atualize a busca")
		}
		cursor = c.Position
	}
	items := []Record{}
	prices := s.prices(ctx)
	for pages := 0; pages < 20 && len(items) < limit; pages++ {
		rows, next, err := s.DB.Page(ctx, s.Orders, "g2", "CLIENT#"+cid, "", limit-len(items), cursor)
		if err != nil {
			return nil, "", err
		}
		rows, err = s.liveClientRows(ctx, cid, rows)
		if err != nil {
			return nil, "", err
		}
		for _, r := range rows {
			if !matches(r, q) || !itemTextMatches(r, q) {
				continue
			}
			v, err := prices.manual(r)
			if err != nil {
				return nil, "", err
			}
			if itemPriceMatches(v, q) {
				items = append(items, v)
			}
		}
		cursor = next
		if cursor == "" {
			break
		}
	}
	next := ""
	if cursor != "" {
		b, _ := json.Marshal(orderItemsCursor{Scope: scope, Position: cursor})
		next = base64.RawURLEncoding.EncodeToString(b)
	}
	return items, next, nil
}

func (s Service) ClientOrderOptions(ctx context.Context, cid string) (Record, error) {
	client, err := s.DB.Get(ctx, s.Customers, "CLIENT#"+cid, "META")
	if err != nil {
		return nil, err
	}
	if client == nil {
		return nil, fmt.Errorf("cliente não encontrado")
	}
	if err = operationAvailable(client); err != nil {
		return nil, err
	}
	rows, err := s.currentClientRows(ctx, client)
	if err != nil {
		return nil, err
	}
	byID := map[string]Record{}
	orderRows := map[string][]Record{}
	for _, r := range rows {
		oid := str(r, "order_id")
		orderRows[oid] = append(orderRows[oid], r)
		if byID[oid] == nil {
			byID[oid] = Record{"order_id": oid, "order_name": str(r, "order_name")}
		}
	}
	orders := []Record{}
	for _, r := range byID {
		n, err := s.receiptInstallments(ctx, str(r, "order_id"), cid, orderRows[str(r, "order_id")])
		if err != nil {
			return nil, err
		}
		r["installments"] = n
		dates, err := s.receiptDates(ctx, str(r, "order_id"), cid)
		if err != nil {
			return nil, err
		}
		merge(r, dates)
		settings, err := s.DB.Get(ctx, s.Orders, "ORDER#"+str(r, "order_id"), "CLIENT#"+cid)
		if err != nil {
			return nil, err
		}
		r["receipt_settings_revision"] = revision(settings)
		orders = append(orders, r)
	}
	sort.Slice(orders, func(i, j int) bool {
		return str(orders[i], "order_name")+str(orders[i], "order_id") < str(orders[j], "order_name")+str(orders[j], "order_id")
	})
	return Record{"orders": orders}, nil
}

// Export is read-only: use the receipt's description/pricing builder without
// creating a verification, public QR, print reservation or checked state.
func (s Service) ClientOrderDocument(ctx context.Context, oid, cid string, q map[string]string) (Record, error) {
	if flag := q["include_payment_data"]; flag != "" && flag != "true" && flag != "false" {
		return nil, fmt.Errorf("opção de dados de pagamento inválida")
	}
	return s.clientOrderDocument(ctx, oid, cid, q, nil)
}

type SelectedDocumentRequest struct {
	ItemIDs            []string `json:"item_ids"`
	IncludePaymentData bool     `json:"include_payment_data,omitempty"`
}

// Selection is an administrative read. It must not affect saved pricing,
// reservations, checking state, print snapshots or the /printing contracts.
func (s Service) ClientSelectedOrderDocument(ctx context.Context, oid, cid string, in SelectedDocumentRequest) (Record, error) {
	if len(in.ItemIDs) == 0 || len(in.ItemIDs) > 50000 {
		return nil, fmt.Errorf("selecione entre 1 e 50000 itens deste pedido")
	}
	selected := map[string]bool{}
	for _, id := range in.ItemIDs {
		if _, err := itemSK(id); err != nil {
			return nil, err
		}
		if selected[id] {
			return nil, fmt.Errorf("item repetido na seleção")
		}
		selected[id] = true
	}
	q := map[string]string{}
	if in.IncludePaymentData {
		q["include_payment_data"] = "true"
	}
	return s.clientOrderDocument(ctx, oid, cid, q, selected)
}

func (s Service) clientOrderDocument(ctx context.Context, oid, cid string, q map[string]string, selected map[string]bool) (Record, error) {
	if err := validateItemFilters(q); err != nil {
		return nil, err
	}
	client, err := s.DB.Get(ctx, s.Customers, "CLIENT#"+cid, "META")
	if err != nil {
		return nil, err
	}
	o, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
	if err != nil {
		return nil, err
	}
	if client == nil || o == nil {
		return nil, fmt.Errorf("cliente ou pedido não encontrado")
	}
	if err = operationAvailable(client); err != nil {
		return nil, err
	}
	if err = operationAvailable(o); err != nil {
		return nil, err
	}
	rows, err := s.clientOrderRows(ctx, oid, cid)
	if err != nil {
		return nil, err
	}
	if selected != nil {
		available := map[string]bool{}
		for _, r := range rows {
			available[str(r, "id")] = true
		}
		for id := range selected {
			if !available[id] {
				return nil, fmt.Errorf("um item selecionado não pertence a este cliente e pedido ou não está disponível; atualize a seleção")
			}
		}
	}
	// Resolve the original customer's installment configuration before narrowing
	// the rows, so choosing a subset does not pick another invoice's default.
	installments, err := s.receiptInstallments(ctx, oid, cid, rows)
	if err != nil {
		return nil, err
	}
	prices := s.prices(ctx)
	descriptions := map[string]string{}
	items := []Record{}
	includePayment := q["include_payment_data"] == "true"
	brands := paymentBrandResolver{s: s, products: map[string]string{}, brands: map[string]string{}}
	var total int64
	for _, r := range rows {
		if selected != nil && !selected[str(r, "id")] {
			continue
		}
		if !itemTextMatches(r, q) {
			continue
		}
		priced, err := prices.manual(r)
		if err != nil {
			return nil, err
		}
		if !itemPriceMatches(priced, q) {
			continue
		}
		item, err := s.receiptItem(ctx, r, prices, descriptions, true)
		if err != nil {
			return nil, err
		}
		// Administrative exports can show the original bases; public QR cannot.
		for _, key := range []string{"value_cents", "cost_price_cents", "spread_percent", "use_csv_price", "sale_base_cents", "sale_base_source", "manual_cost", "manual_sale"} {
			item[key] = priced[key]
		}
		if includePayment {
			name, err := brands.name(ctx, priced)
			if err != nil {
				return nil, err
			}
			item["brand_name"] = name
		}
		total += cents(item, "sale_price_cents")
		items = append(items, item)
	}
	doc := Record{"customer_name": str(client, "name"), "neighborhood": str(client, "neighborhood"), "order_name": str(o, "name"), "order_id": oid, "items": items, "total_sale_price_cents": total, "installments": installments, "created_at": now()}
	dates, err := s.receiptDates(ctx, oid, cid)
	if err != nil {
		return nil, err
	}
	if err = addInstallmentSchedule(doc, dates); err != nil {
		return nil, err
	}
	if selected != nil {
		doc["export_scope"] = "selected"
	}
	if includePayment {
		if err = addPaymentAllocations(doc); err != nil {
			return nil, err
		}
	}
	return doc, nil
}
