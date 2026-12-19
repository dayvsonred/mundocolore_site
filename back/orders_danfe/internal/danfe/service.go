package danfe

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

type Service struct {
	DB                                    Store
	Invoices, Orders, Customers, Products string
	Documents                             DocumentStore
	Logs, SiteURL                         string
}
type ImportRequest struct {
	Filename          string            `json:"filename"`
	Content           string            `json:"content_base64"`
	CollectionKey     string            `json:"collection_key"`
	OrderID           string            `json:"order_id"`
	DryRun            bool              `json:"dry_run"`
	ImportNonce       string            `json:"import_nonce"`
	ClientResolutions map[string]string `json:"client_resolutions"`
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }
func newID() string {
	b := make([]byte, 16)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func record(pk, sk, entity string) Record {
	return Record{"pk": pk, "sk": sk, "entity_type": entity, "created_at": now()}
}
func merge(dst, src Record) Record {
	for k, v := range src {
		dst[k] = v
	}
	return dst
}
func payload(r ImportRequest) ([]byte, error) {
	b, e := base64.StdEncoding.DecodeString(r.Content)
	if e != nil {
		return nil, fmt.Errorf("arquivo base64 inválido")
	}
	if len(b) == 0 || len(b) > 2*1024*1024 {
		return nil, fmt.Errorf("arquivo deve ter entre 1 byte e 2 MB")
	}
	return b, nil
}
func public(r Record) Record {
	out := Record{}
	for k, v := range r {
		if k != "pk" && k != "sk" && !strings.HasPrefix(k, "g1") && !strings.HasPrefix(k, "g2") && !strings.HasPrefix(k, "g3") && k != "owner" && k != "lease_until" {
			out[k] = v
		}
	}
	return out
}
func (s Service) collection(ctx context.Context, k string) (Record, error) {
	r, e := s.DB.Get(ctx, s.Products, "COLLECTION#"+k, "")
	// The catalog has a simple `id` key; DynamoStore uses a dedicated catalog reader.
	if e != nil {
		return nil, e
	}
	if r == nil || str(r, "entity_type") != "collection" {
		return nil, fmt.Errorf("coleção não encontrada")
	}
	return r, nil
}
func collectionFields(c Record) Record {
	return Record{"collection_key": str(c, "collection_key"), "collection": str(c, "name"), "brand": str(c, "brand_key"), "year": str(c, "year")}
}
func (s Service) CreateOrder(ctx context.Context, name, k, user string) (Record, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || len(name) > 200 {
		return nil, fmt.Errorf("informe o nome do pedido (até 200 caracteres)")
	}
	c, e := s.collection(ctx, k)
	if e != nil {
		return nil, e
	}
	id := newID()
	r := merge(record("ORDER#"+id, "META", "manual_order"), collectionFields(c))
	merge(r, Record{"id": id, "name": name, "source": "manual_csv", "created_by": user, "g1pk": "ORDERS", "g1sk": now() + "#" + id})
	e = s.DB.Put(ctx, s.Orders, r, true)
	return public(r), e
}
func (s Service) ImportXML(ctx context.Context, req ImportRequest, user string) (Record, error) {
	b, e := payload(req)
	if e != nil {
		return nil, e
	}
	inv, e := ParseXML(b)
	if e != nil {
		return nil, e
	}
	c, e := s.collection(ctx, req.CollectionKey)
	if e != nil {
		return nil, e
	}
	spread, e := spreadBPS(c["spread_default_percent"])
	if e != nil {
		return nil, e
	}
	for _, item := range inv.Items {
		cost, err := xmlCost(str(item, "vUnCom"))
		if err != nil {
			return nil, fmt.Errorf("item %s: %w", str(item, "nItem"), err)
		}
		source := "danfe_xml"
		if strings.TrimSpace(str(item, "vUnCom")) == "" {
			source = "none"
		}
		merge(item, priceFields(cost, spread, source))
	}
	if req.OrderID != "" {
		o, err := s.DB.Get(ctx, s.Orders, "ORDER#"+req.OrderID, "META")
		if err != nil {
			return nil, err
		}
		if o == nil || str(o, "collection_key") != req.CollectionKey {
			return nil, fmt.Errorf("pedido não pertence à coleção selecionada")
		}
	}
	previous, e := s.DB.Get(ctx, s.Invoices, "NFE#"+inv.Key, "META")
	if e != nil {
		return nil, e
	}
	if previous != nil && (str(previous, "content_hash") != digest(b) || str(previous, "collection_key") != req.CollectionKey || str(previous, "order_id") != req.OrderID) {
		return nil, fmt.Errorf("nota já cadastrada com outro conteúdo ou contexto")
	}
	if req.DryRun {
		return Record{"invoice": inv, "already_imported": previous != nil && str(previous, "status") == "complete"}, nil
	}
	if previous != nil && str(previous, "status") == "complete" {
		return Record{"key": inv.Key, "already_imported": true, "item_count": len(inv.Items)}, nil
	}
	meta := merge(record("NFE#"+inv.Key, "META", "invoice"), collectionFields(c))
	meta["spread_percent"] = float64(spread) / 100
	meta["installments"] = 3
	merge(meta, Record{"key": inv.Key, "header": inv.Header, "warnings": inv.Warnings, "filename": req.Filename, "content_hash": digest(b), "order_id": req.OrderID, "created_by": user, "item_count": len(inv.Items), "g1pk": "INVOICES", "g1sk": now() + "#" + inv.Key})
	owner := newID()
	if e = s.DB.Acquire(ctx, s.Invoices, meta, owner); e != nil {
		return nil, e
	}
	if s.Documents != nil {
		key := "notes/" + inv.Key + "/" + digest(b) + ".xml"
		if e = s.Documents.Put(ctx, key, b, "application/xml"); e != nil {
			return nil, e
		}
		meta["xml_key"] = key
	}
	invoiceRows := []Record{}
	for _, item := range inv.Items {
		r := merge(record("NFE#"+inv.Key, "ITEM#"+str(item, "nItem"), "invoice_item"), item)
		merge(r, collectionFields(c))
		r["invoice_key"] = inv.Key
		for n, field := range []string{"cEAN", "cEANTrib"} {
			ean := str(item, field)
			if validEAN(ean) {
				prefix := fmt.Sprintf("g%d", n+1)
				r[prefix+"pk"] = "EAN#" + ean
				r[prefix+"sk"] = inv.Key + "#" + str(item, "nItem")
			}
		}
		if v := str(item, "variant"); v != "" {
			r["g3pk"] = "VARIANT#" + req.CollectionKey + "#" + v
			r["g3sk"] = inv.Key + "#" + str(item, "nItem")
		}
		invoiceRows = append(invoiceRows, r)
	}
	if e = s.DB.BatchPut(ctx, s.Invoices, invoiceRows); e != nil {
		return nil, e
	}
	if e = s.DB.Finish(ctx, s.Invoices, meta, owner); e != nil {
		return nil, e
	}
	return Record{"key": inv.Key, "item_count": len(inv.Items), "warnings": inv.Warnings, "already_imported": false}, nil
}
func validEAN(v string) bool {
	if len(v) != 8 && len(v) != 12 && len(v) != 13 && len(v) != 14 {
		return false
	}
	for _, r := range v {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (s Service) ImportCSV(ctx context.Context, req ImportRequest, user string) (Record, error) {
	b, e := payload(req)
	if e != nil {
		return nil, e
	}
	p, e := ParseCSV(b)
	if e != nil {
		return nil, e
	}
	o, e := s.DB.Get(ctx, s.Orders, "ORDER#"+req.OrderID, "META")
	if e != nil {
		return nil, e
	}
	if o == nil {
		return nil, fmt.Errorf("pedido não encontrado")
	}
	if len(req.ImportNonce) > 64 {
		return nil, fmt.Errorf("identificador de importação inválido")
	}
	id := digest(append([]byte(str(o, "id")+"#"+req.ImportNonce+"#"), b...))
	previous, e := s.DB.Get(ctx, s.Orders, "ORDER#"+req.OrderID, "IMPORT#"+id)
	if e != nil {
		return nil, e
	}
	if previous != nil && str(previous, "status") == "complete" {
		return Record{"import_id": id, "already_imported": true, "row_count": len(p.Rows)}, nil
	}
	prices := s.prices(ctx)
	rowPrices := make([]Record, len(p.Rows))
	for n := range p.Rows {
		row := &p.Rows[n]
		priced, err := prices.manual(Record{"collection_key": str(o, "collection_key"), "order_id": req.OrderID,
			"code": row.Code, "size": row.Size, "color": row.Color, "value_cents": row.ValueCents})
		if err != nil {
			return nil, err
		}
		row.CostPriceCents, row.SalePriceCents = cents(priced, "cost_price_cents"), cents(priced, "sale_price_cents")
		row.SpreadPercent, row.PriceSource = priced["spread_percent"].(float64), str(priced, "price_source")
		rowPrices[n] = Record{"cost_price_cents": row.CostPriceCents, "sale_price_cents": row.SalePriceCents,
			"spread_percent": row.SpreadPercent, "price_source": row.PriceSource}
		if key := str(priced, "price_invoice_key"); key != "" {
			rowPrices[n]["price_invoice_key"] = key
		}
	}
	candidates := map[string][]Record{}
	resolutions := map[string]string{}
	unresolved := []string{}
	previousResolutions := map[string]string{}
	if previous != nil {
		_ = json.Unmarshal([]byte(str(previous, "resolutions")), &previousResolutions)
	}
	for _, name := range p.Clients {
		rows, err := all(ctx, s.DB, s.Customers, "g2", "NAME#"+name, "")
		if err != nil {
			return nil, err
		}
		candidates[name] = []Record{}
		for _, c := range rows {
			candidates[name] = append(candidates[name], public(c))
		}
		choice := req.ClientResolutions[name]
		if saved := previousResolutions[name]; saved != "" {
			generated := digest([]byte(id + "#" + name))[:32]
			if choice == "" || choice == saved || (choice == "new" && saved == generated) {
				resolutions[name] = saved
				continue
			}
			return nil, fmt.Errorf("reenvie a importação com as mesmas escolhas de clientes")
		}
		if choice == "" && len(rows) > 0 {
			unresolved = append(unresolved, name)
			continue
		}
		if choice == "" || choice == "new" {
			resolutions[name] = digest([]byte(id + "#" + name))[:32]
			continue
		}
		found := false
		for _, c := range rows {
			if str(c, "id") == choice {
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("cliente selecionado não corresponde ao nome %s", name)
		}
		resolutions[name] = choice
	}
	preview := Record{"preview": p, "client_candidates": candidates, "unresolved_clients": unresolved, "import_id": id, "already_imported": false}
	if req.DryRun {
		return preview, nil
	}
	if len(p.Errors) > 0 {
		return nil, fmt.Errorf("corrija os erros do CSV antes de importar")
	}
	if len(unresolved) > 0 {
		return nil, fmt.Errorf("selecione os clientes existentes ou crie novos na prévia")
	}
	resolutionJSON, _ := json.Marshal(resolutions)
	if previous != nil && str(previous, "resolutions") != string(resolutionJSON) {
		return nil, fmt.Errorf("reenvie a importação com as mesmas escolhas de clientes")
	}
	meta := record("ORDER#"+req.OrderID, "IMPORT#"+id, "csv_import")
	merge(meta, Record{"id": id, "order_id": req.OrderID, "filename": req.Filename, "content_hash": digest(b), "row_count": len(p.Rows), "client_count": len(p.Clients), "repeated_rows": p.RepeatedRows, "created_by": user, "resolutions": string(resolutionJSON)})
	owner := newID()
	release, err := s.beginManualImport(ctx, req.OrderID, owner)
	if err != nil {
		return nil, err
	}
	defer release()
	if e = s.DB.Acquire(ctx, s.Orders, meta, owner); e != nil {
		return nil, e
	}
	createdClients := map[string]bool{}
	canonicalClients := map[string]Record{}
	orderRows := []Record{}
	for n, row := range p.Rows {
		cid := resolutions[row.Client]
		if !createdClients[cid] && (req.ClientResolutions[row.Client] == "" || req.ClientResolutions[row.Client] == "new") {
			c := customerRecord(cid, row.Client, user)
			c["original_name"] = row.OriginalClient
			c["import_id"] = id
			if e = s.DB.Put(ctx, s.Customers, c, true); e != nil && e != ErrConflict {
				return nil, e
			}
			createdClients[cid] = true
		}
		canonical, ok := canonicalClients[cid]
		if !ok {
			var err error
			canonical, err = s.activeCustomer(ctx, cid)
			if err != nil {
				return nil, err
			}
			canonicalClients[cid] = canonical
		}
		cid = str(canonical, "id")
		r := record("ORDER#"+req.OrderID, fmt.Sprintf("ITEM#%s#%06d", id, row.Line), "manual_item")
		merge(r, Record{"id": id + fmt.Sprintf("-%06d", row.Line), "order_id": req.OrderID, "order_name": str(o, "name"), "import_id": id, "line": row.Line, "client_id": cid, "client_name": row.Client, "original_client": row.OriginalClient, "code": row.Code, "color": row.Color, "size": row.Size, "value": row.Value, "value_cents": row.ValueCents, "quantity": 1, "notes": row.Notes, "source": "manual_csv", "collection_key": str(o, "collection_key"), "brand": str(o, "brand"), "year": str(o, "year"), "collection": str(o, "collection"), "g2pk": "CLIENT#" + cid, "g2sk": req.OrderID + "#" + id + fmt.Sprintf("#%06d", row.Line), "g3pk": "VARIANT#" + str(o, "collection_key") + "#" + variant(row.Code, row.Size, row.Color), "g3sk": req.OrderID + "#" + id + fmt.Sprintf("#%06d", row.Line)})
		merge(r, rowPrices[n])
		r["client_name"] = str(canonical, "name")
		orderRows = append(orderRows, r)
	}
	releaseCustomers, err := s.leaseImportCustomers(ctx, orderRows, owner)
	if err != nil {
		return nil, err
	}
	defer releaseCustomers()
	if e = s.DB.BatchPut(ctx, s.Orders, orderRows); e != nil {
		return nil, e
	}
	if e = s.DB.Finish(ctx, s.Orders, meta, owner); e != nil {
		return nil, e
	}
	return Record{"import_id": id, "row_count": len(p.Rows), "client_count": len(p.Clients), "repeated_rows": p.RepeatedRows, "already_imported": false}, nil
}
func customerRecord(id, name, user string) Record {
	r := record("CLIENT#"+id, "META", "manual_customer")
	return merge(r, Record{"id": id, "name": normalized(name), "status": "draft", "created_by": user, "updated_at": now(), "g1pk": "CUSTOMERS", "g1sk": normalized(name) + "#" + id, "g2pk": "NAME#" + normalized(name), "g2sk": id, "order_ids": []string{}, "order_ids_complete": true})
}
func (s Service) SaveCustomer(ctx context.Context, id string, input Record, user string) (Record, error) {
	var r Record
	var e error
	create := id == ""
	if create {
		id = newID()
		r = customerRecord(id, str(input, "name"), user)
	} else {
		r, e = s.DB.Get(ctx, s.Customers, "CLIENT#"+id, "META")
		if e != nil {
			return nil, e
		}
		if r == nil {
			return nil, fmt.Errorf("cliente não encontrado")
		}
		if e = operationAvailable(r); e != nil {
			return nil, e
		}
	}
	oldRevision := revision(r)
	r, dateChanged, e := prepareCustomerUpdate(r, input, user)
	if e != nil {
		return nil, e
	}
	changes := []Change{{Table: s.Customers, Item: r, Create: create, Revision: oldRevision}}
	if dateChanged {
		changes = append(changes, s.logChange("customer_installment_dates_updated", id, user, Record{"client_id": id, "installment_start_date": str(r, "installment_start_date"), "fixed_due_day": r["fixed_due_day"] == true}))
	}
	e = s.DB.Atomic(ctx, changes)
	return public(r), e
}

// Share customer validation and indexes with external linking, so both updates
// can commit together with the submission status and audit entry.
func prepareCustomerUpdate(r Record, input Record, user string) (Record, bool, error) {
	if e := checkExpectedRevision(r, input); e != nil {
		return nil, false, e
	}
	oldRevision := revision(r)
	dateChanged, e := datePatch(r, input)
	if e != nil {
		return nil, false, e
	}
	for _, k := range []string{"name", "phone", "email", "cpf", "postal_code", "street", "number", "complement", "neighborhood", "city", "state", "referral_name", "notes", "status"} {
		if v, ok := input[k]; ok {
			value, yes := v.(string)
			if !yes || len(value) > 2000 {
				return nil, false, fmt.Errorf("campo inválido: %s", k)
			}
			if k == "referral_name" && !validReferralName(value) {
				return nil, false, fmt.Errorf("indicação inválida (até 200 caracteres)")
			}
			r[k] = strings.TrimSpace(value)
		}
	}
	if value, present := input["cpf"]; present {
		text, _ := value.(string)
		if !numericContact.MatchString(text) || (strings.TrimSpace(text) != "" && !validCPF(phoneDigits(text))) {
			return nil, false, fmt.Errorf("CPF inválido")
		}
		r["cpf"] = phoneDigits(text)
	}
	r["name"] = normalized(str(r, "name"))
	r["state"] = normalized(str(r, "state"))
	if str(r, "name") == "" || len(str(r, "name")) > 200 {
		return nil, false, fmt.Errorf("nome obrigatório (até 200 caracteres)")
	}
	if str(r, "status") != "draft" && str(r, "status") != "complete" {
		return nil, false, fmt.Errorf("situação inválida")
	}
	if str(r, "status") == "complete" {
		for _, k := range []string{"phone", "street", "number", "neighborhood", "city", "state"} {
			if str(r, k) == "" {
				return nil, false, fmt.Errorf("para concluir, preencha: %s", k)
			}
		}
	}
	r["g1sk"] = str(r, "name") + "#" + str(r, "id")
	r["g2pk"] = "NAME#" + str(r, "name")
	r["updated_at"] = now()
	r["updated_by"] = user
	r["revision"] = oldRevision + 1
	return r, dateChanged, nil
}

func (s Service) committed(ctx context.Context, rows []Record) ([]Record, error) {
	out := []Record{}
	checked := map[string]bool{}
	ordersChecked := map[string]bool{}
	for _, r := range rows {
		oid := str(r, "order_id")
		if !ordersChecked[oid] {
			o, e := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
			if e != nil {
				return nil, e
			}
			if e = operationAvailable(o); e != nil {
				return nil, e
			}
			ordersChecked[oid] = true
		}
		k := str(r, "order_id") + "#" + str(r, "import_id")
		done, ok := checked[k]
		if !ok {
			i, e := s.DB.Get(ctx, s.Orders, "ORDER#"+str(r, "order_id"), "IMPORT#"+str(r, "import_id"))
			if e != nil {
				return nil, e
			}
			done = i != nil && str(i, "status") == "complete"
			checked[k] = done
		}
		if done {
			out = append(out, r)
		}
	}
	return out, nil
}
func matches(r Record, q map[string]string) bool {
	for _, k := range []string{"brand", "year", "collection_key", "order_id", "status"} {
		if q[k] != "" && str(r, k) != q[k] {
			return false
		}
	}
	if q["q"] != "" && !strings.Contains(normalized(str(r, "name")+" "+str(r, "phone")), normalized(q["q"])) {
		return false
	}
	return true
}
func (s Service) List(ctx context.Context, kind string, q map[string]string, limit int) (Record, error) {
	if kind == "customers-manual" {
		return s.ListCustomers(ctx, q, limit)
	}
	table, pk := s.Orders, "ORDERS"
	if kind == "danfe" {
		table, pk = s.Invoices, "INVOICES"
	}
	rows, next, e := s.DB.Page(ctx, table, "g1", pk, "", limit, q["cursor"])
	if e != nil {
		return nil, e
	}
	out := []Record{}
	prices := s.prices(ctx)
	for _, r := range rows {
		if kind == "danfe" && str(r, "status") != "complete" {
			continue
		}
		if matches(r, q) {
			if kind == "danfe" {
				r["installments"] = installmentCount(r["installments"])
				spread, err := prices.invoiceSpread(r)
				if err != nil {
					return nil, err
				}
				r["spread_percent"] = float64(spread) / 100
			}
			out = append(out, public(r))
		}
	}
	return Record{"items": out, "next_cursor": next}, nil
}
func (s Service) invoiceMatches(ctx context.Context, r Record) ([]Record, error) {
	rows, e := all(ctx, s.DB, s.Invoices, "g3", "VARIANT#"+str(r, "collection_key")+"#"+variant(str(r, "code"), str(r, "size"), str(r, "color")), "")
	if e != nil {
		return nil, e
	}
	// Numeric size padding is equivalent. Keep the supplier, style and original
	// color distinct so genuinely ambiguous products still remain unresolved.
	products := map[string]bool{}
	out := []Record{}
	for _, i := range rows {
		h, err := s.DB.Get(ctx, s.Invoices, "NFE#"+str(i, "invoice_key"), "META")
		if err != nil {
			return nil, err
		}
		if h == nil || str(h, "status") != "complete" {
			continue
		}
		if oid := str(h, "order_id"); oid != "" && oid != str(r, "order_id") {
			continue
		}
		products[productIdentity(str(i, "cProd"))] = true
		out = append(out, public(i))
	}
	if len(products) > 1 {
		return []Record{}, nil
	}
	return out, nil
}
func (s Service) Detail(ctx context.Context, kind, id string, q map[string]string, limit int) (Record, error) {
	if kind == "orders-manual" {
		return s.OrderDetail(ctx, id, q, limit)
	}
	if kind == "customers-manual" {
		r, e := s.DB.Get(ctx, s.Customers, "CLIENT#"+id, "META")
		if e != nil {
			return nil, e
		}
		if r == nil {
			return nil, fmt.Errorf("cliente não encontrado")
		}
		return public(r), nil
	}
	table, pk, prefix := s.Orders, "ORDER#"+id, "ITEM#"
	if kind == "danfe" {
		table, pk = s.Invoices, "NFE#"+id
	}
	h, e := s.DB.Get(ctx, table, pk, "META")
	if e != nil {
		return nil, e
	}
	if h == nil {
		return nil, fmt.Errorf("registro não encontrado")
	}
	if kind == "danfe" && str(h, "status") != "complete" {
		return nil, ErrConflict
	}
	rows, next, e := s.DB.Page(ctx, table, "", pk, prefix, limit, q["cursor"])
	if e != nil {
		return nil, e
	}
	if kind != "danfe" {
		rows, e = s.committed(ctx, rows)
		if e != nil {
			return nil, e
		}
	}
	out := []Record{}
	prices := s.prices(ctx)
	if kind == "danfe" {
		prices.invoices[id] = h
		h["installments"] = installmentCount(h["installments"])
		spread, err := prices.invoiceSpread(h)
		if err != nil {
			return nil, err
		}
		h["spread_percent"] = float64(spread) / 100
	}
	for _, r := range rows {
		if q["client_id"] != "" && str(r, "client_id") != q["client_id"] {
			continue
		}
		v := public(r)
		if kind != "danfe" {
			v, e = prices.manual(r)
		} else {
			var fields Record
			fields, e = prices.invoiceFields(r, h)
			merge(v, fields)
		}
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	response := Record{"record": public(h), "items": out, "next_cursor": next}
	if kind != "danfe" {
		imports, err := all(ctx, s.DB, s.Orders, "", pk, "IMPORT#")
		if err != nil {
			return nil, err
		}
		history := []Record{}
		for _, i := range imports {
			history = append(history, public(i))
		}
		response["imports"] = history
	}
	return response, nil
}
func (s Service) ClientOrders(ctx context.Context, id string, q map[string]string, limit int) (Record, error) {
	client, e := s.DB.Get(ctx, s.Customers, "CLIENT#"+id, "META")
	if e != nil {
		return nil, e
	}
	if client == nil {
		return nil, fmt.Errorf("cliente não encontrado")
	}
	if e = operationAvailable(client); e != nil {
		return nil, e
	}
	items, next, e := s.clientItemsPage(ctx, id, q, limit)
	if e != nil {
		return nil, e
	}
	installmentsByOrder := map[string]int64{}
	for _, item := range items {
		oid := str(item, "order_id")
		n, ok := installmentsByOrder[oid]
		if !ok {
			rows, err := s.clientOrderRows(ctx, oid, id)
			if err != nil {
				return nil, err
			}
			n, err = s.receiptInstallments(ctx, oid, id, rows)
			if err != nil {
				return nil, err
			}
			installmentsByOrder[oid] = n
		}
		item["installments"] = n
	}
	return Record{"client": public(client), "items": items, "next_cursor": next}, nil
}

func (s Service) LookupEAN(ctx context.Context, ean string, q map[string]string) (Record, error) {
	prices := s.prices(ctx)
	linkedCache := map[string][]Record{}
	if !validEAN(ean) {
		return nil, fmt.Errorf("código de barras inválido")
	}
	products := []Record{}
	seen := map[string]bool{}
	clients := map[string]Record{}
	seenOrders := map[string]bool{}
	for _, index := range []string{"g1", "g2"} {
		items, e := all(ctx, s.DB, s.Invoices, index, "EAN#"+ean, "")
		if e != nil {
			return nil, e
		}
		for _, i := range items {
			k := str(i, "invoice_key") + "#" + str(i, "nItem")
			if seen[k] {
				continue
			}
			seen[k] = true
			// Order filtering belongs to the matched manual rows. An invoice may be
			// shared by several orders and its items do not carry an order_id.
			if !matches(i, map[string]string{"brand": q["brand"], "year": q["year"], "collection_key": q["collection_key"]}) {
				continue
			}
			h, err := s.DB.Get(ctx, s.Invoices, "NFE#"+str(i, "invoice_key"), "META")
			if err != nil {
				return nil, err
			}
			if h == nil || str(h, "status") != "complete" {
				continue
			}
			fields, err := prices.invoiceFields(i, h)
			if err != nil {
				return nil, err
			}
			products = append(products, merge(public(i), fields))
			if str(i, "code") == "" || str(i, "size") == "" || str(i, "color") == "" {
				continue
			}
			rows, err := all(ctx, s.DB, s.Orders, "g3", "VARIANT#"+str(i, "collection_key")+"#"+variant(str(i, "code"), str(i, "size"), str(i, "color")), "")
			if err != nil {
				return nil, err
			}
			// Global indexes may still expose the old variant just after an edit.
			// Resolve candidates from the base table before trusting their identity.
			keys := []Record{}
			for _, row := range rows {
				keys = append(keys, Record{"pk": str(row, "pk"), "sk": str(row, "sk")})
			}
			if len(keys) > 0 {
				rows, err = s.DB.BatchGet(ctx, s.Orders, keys)
				if err != nil {
					return nil, err
				}
			}
			rows, err = s.committed(ctx, rows)
			if err != nil {
				return nil, err
			}
			for _, r := range rows {
				if own := str(r, "barcode"); str(r, "source") == "manual_entry" && own != "" && own != ean {
					continue
				}
				if str(r, "collection_key") != str(i, "collection_key") || variant(str(r, "code"), str(r, "size"), str(r, "color")) != variant(str(i, "code"), str(i, "size"), str(i, "color")) {
					continue
				}
				if !matches(r, q) {
					continue
				}
				if oid := str(h, "order_id"); oid != "" && oid != str(r, "order_id") {
					continue
				}
				rk := str(r, "id")
				if seenOrders[rk] {
					continue
				}
				ck := str(r, "collection_key") + "#" + str(r, "order_id") + "#" + variant(str(r, "code"), str(r, "size"), str(r, "color"))
				linked, ok := linkedCache[ck]
				if !ok {
					var er error
					linked, er = s.invoiceMatches(ctx, r)
					if er != nil {
						return nil, er
					}
					linkedCache[ck] = linked
				}
				same := false
				for _, v := range linked {
					if str(v, "cEAN") == ean || str(v, "cEANTrib") == ean {
						same = true
					}
				}
				if !same {
					continue
				}
				seenOrders[rk] = true
				cid := str(r, "client_id")
				c := clients[cid]
				if c == nil {
					customer, er := s.DB.Get(ctx, s.Customers, "CLIENT#"+cid, "META")
					if er != nil {
						return nil, er
					}
					if customer == nil {
						continue
					}
					c = Record{"client": public(customer), "items": []Record{}, "quantity": 0}
					clients[cid] = c
				}
				priced, er := prices.manual(r)
				if er != nil {
					return nil, er
				}
				c["items"] = append(c["items"].([]Record), priced)
				c["quantity"] = c["quantity"].(int) + 1
			}
		}
	}
	manualProducts, err := s.manualBarcodeMatches(ctx, ean, q, clients, seenOrders, prices)
	if err != nil {
		return nil, err
	}
	products = append(products, manualProducts...)
	ids := []string{}
	for id := range clients {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	list := []Record{}
	for _, id := range ids {
		list = append(list, clients[id])
	}
	return Record{"ean": ean, "products": products, "clients": list}, nil
}
