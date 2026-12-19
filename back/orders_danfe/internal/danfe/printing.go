package danfe

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

func uuid() string {
	h := newID()
	return h[:8] + "-" + h[8:12] + "-4" + h[13:16] + "-a" + h[17:20] + "-" + h[20:]
}
func records(v interface{}) []Record {
	b, _ := json.Marshal(v)
	out := []Record{}
	_ = json.Unmarshal(b, &out)
	return out
}
func safePrintItem(r Record) Record {
	return Record{"id": str(r, "id"), "code": str(r, "code"), "color": str(r, "color"), "size": normalizedSize(str(r, "size")), "description": str(r, "description"), "quantity": 1, "bipado": r["bipado"] == true, "bipado_at": str(r, "bipado_at")}
}

// Receipt-only fields. Keep them outside safePrintItem, which also serves the
// unauthenticated QR view and individual labels.
func (p *pricing) receiptFields(r Record) (Record, error) {
	priced, err := p.manual(r)
	if err != nil {
		return nil, err
	}
	barcode := str(r, "barcode")
	for _, note := range records(priced["invoices"]) {
		if barcode != "" {
			break
		}
		if str(note, "invoice_key") != str(priced, "price_invoice_key") {
			continue
		}
		for _, field := range []string{"cEAN", "cEANTrib"} {
			if value := str(note, field); validEAN(value) {
				barcode = value
				break
			}
		}
		if barcode != "" {
			break
		}
	}
	return Record{"barcode": barcode, "sale_price_cents": cents(priced, "sale_price_cents")}, nil
}
func logRecord(pk, sk, kind, user string) Record {
	r := record(pk, sk, kind)
	r["created_by"] = user
	r["revision"] = int64(1)
	zone, e := time.LoadLocation("America/Sao_Paulo")
	if e != nil {
		zone = time.FixedZone("BRT", -3*3600)
	}
	r["server_day"] = time.Now().In(zone).Format("2006-01-02")
	r["g2pk"] = "DAY#" + str(r, "server_day")
	r["g2sk"] = str(r, "created_at") + "#" + pk + "#" + sk
	return r
}
func (s Service) logChange(event, ref, user string, details Record) Change {
	id := uuid()
	r := logRecord("EVENT#"+id, "META", "print_event", user)
	merge(r, details)
	r["event"] = event
	r["reference_id"] = ref
	r["g1pk"] = "EVENTS"
	r["g1sk"] = str(r, "created_at") + "#" + id
	return Change{Table: s.Logs, Item: r, Create: true}
}
func (s Service) PrintingLookup(ctx context.Context, in Record, user string) (Record, error) {
	requestID, ean, kind := str(in, "request_id"), strings.TrimSpace(str(in, "ean")), str(in, "kind")
	if requestID == "" || len(requestID) > 80 {
		return nil, fmt.Errorf("request_id obrigatório (até 80 caracteres)")
	}
	if kind != "label" && kind != "order" {
		return nil, fmt.Errorf("tipo deve ser label ou order")
	}
	id := digest([]byte(user + "#" + requestID))[:32]
	fingerprint := digest([]byte(ean + "#" + kind + "#" + str(in, "order_id")))
	v, e := s.DB.Get(ctx, s.Logs, "VERIFY#"+id, "META")
	if e != nil {
		return nil, e
	}
	if v != nil {
		if str(v, "fingerprint") != fingerprint {
			return nil, fmt.Errorf("request_id já usado com outra busca")
		}
		if str(v, "status") != "searching" {
			return s.verificationResponse(ctx, v)
		}
	} else {
		v = logRecord("VERIFY#"+id, "META", "verification", user)
		merge(v, Record{"id": id, "verification_id": uuid(), "fingerprint": fingerprint, "ean": ean, "kind": kind, "status": "searching", "g1pk": "VERIFICATIONS", "g1sk": now() + "#" + id})
		if e = s.DB.Put(ctx, s.Logs, v, true); e != nil {
			return nil, e
		}
	}
	result, err := s.LookupEAN(ctx, ean, map[string]string{"order_id": str(in, "order_id")})
	old := revision(v)
	v["revision"] = old + 1
	candidates := []Record{}
	if err != nil {
		v["status"] = "invalid"
		v["message"] = "Código inválido ou falha na consulta. Faça uma nova verificação."
	} else {
		for _, found := range records(result["clients"]) {
			client, _ := found["client"].(Record)
			if client == nil {
				b, _ := json.Marshal(found["client"])
				_ = json.Unmarshal(b, &client)
			}
			groups := map[string][]Record{}
			for _, line := range records(found["items"]) {
				groups[str(line, "order_id")] = append(groups[str(line, "order_id")], line)
			}
			for oid, lines := range groups {
				ids := []string{}
				for _, r := range lines {
					ids = append(ids, str(r, "id"))
				}
				sort.Strings(ids)
				candidates = append(candidates, Record{"client_id": str(client, "id"), "order_id": oid, "customer_name": str(client, "name"), "neighborhood": str(client, "neighborhood"), "order_name": str(lines[0], "order_name"), "matched_item_ids": ids})
			}
		}
		sort.Slice(candidates, func(i, j int) bool {
			return str(candidates[i], "client_id")+str(candidates[i], "order_id") < str(candidates[j], "client_id")+str(candidates[j], "order_id")
		})
		v["status"] = "needs_selection"
		if len(candidates) == 0 {
			v["status"] = "not_found"
		}
		v["candidates"] = candidates
	}
	if e = s.DB.Atomic(ctx, []Change{{Table: s.Logs, Item: v, Revision: old}}); e != nil {
		return nil, e
	}
	if len(candidates) == 1 {
		return s.SelectPrinting(ctx, id, candidates[0], user)
	}
	return s.verificationResponse(ctx, v)
}
func (s Service) verificationResponse(ctx context.Context, v Record) (Record, error) {
	out := Record{"id": str(v, "id"), "verification_id": str(v, "verification_id"), "status": str(v, "status"), "ean": str(v, "ean"), "kind": str(v, "kind"), "created_at": str(v, "created_at"), "candidates": v["candidates"], "message": str(v, "message")}
	out["order_id"], out["client_id"] = str(v, "order_id"), str(v, "client_id")
	if str(v, "status") == "ready" {
		doc, e := s.snapshot(ctx, str(v, "snapshot_id"), str(v, "kind") == "order")
		if e != nil {
			return nil, e
		}
		doc["qr_content"] = strings.TrimRight(s.SiteURL, "/") + "/pedido-publico/" + str(v, "public_token")
		doc["kind"] = str(v, "kind")
		if str(v, "kind") == "label" {
			h, err := s.DB.Get(ctx, s.Logs, "SNAPSHOT#"+str(v, "snapshot_id"), "META")
			if err != nil {
				return nil, err
			}
			doc["installments"] = installmentCount(h["installments"])
		}
		addLabelProduct(doc, v, "")
		out["document"] = doc
	}
	return out, nil
}
func (s Service) SelectPrinting(ctx context.Context, id string, in Record, user string) (Record, error) {
	v, e := s.DB.Get(ctx, s.Logs, "VERIFY#"+id, "META")
	if e != nil {
		return nil, e
	}
	if v == nil || str(v, "created_by") != user {
		return nil, fmt.Errorf("verificação não encontrada")
	}
	if str(v, "status") == "ready" {
		if str(v, "client_id") != str(in, "client_id") || str(v, "order_id") != str(in, "order_id") {
			return nil, ErrConflict
		}
		return s.verificationResponse(ctx, v)
	}
	if str(v, "status") == "building" {
		until, _ := time.Parse(time.RFC3339Nano, str(v, "build_until"))
		if time.Now().Before(until) {
			return nil, ErrConflict
		}
	} else if str(v, "status") != "needs_selection" {
		return nil, fmt.Errorf("verificação não disponível para seleção")
	}
	var choice Record
	for _, c := range records(v["candidates"]) {
		if str(c, "client_id") == str(in, "client_id") && str(c, "order_id") == str(in, "order_id") {
			choice = c
			break
		}
	}
	if choice == nil {
		return nil, fmt.Errorf("selecione uma das opções encontradas")
	}
	c, e := s.DB.Get(ctx, s.Customers, "CLIENT#"+str(choice, "client_id"), "META")
	if e != nil {
		return nil, e
	}
	if c == nil || str(c, "name") == "" {
		return nil, fmt.Errorf("preencha o nome em Clientes manuais antes de imprimir")
	}
	o, e := s.DB.Get(ctx, s.Orders, "ORDER#"+str(choice, "order_id"), "META")
	if e != nil {
		return nil, e
	}
	if o == nil {
		return nil, fmt.Errorf("pedido não encontrado")
	}
	if lookupPredatesEdit(o, v) {
		return nil, fmt.Errorf("Itens do pedido foram editados. Faça uma nova busca antes de selecionar.")
	}
	rows, e := s.clientOrderRows(ctx, str(o, "id"), str(c, "id"))
	if e != nil {
		return nil, e
	}
	installments, e := s.receiptInstallments(ctx, str(o, "id"), str(c, "id"), rows)
	if e != nil {
		return nil, e
	}
	dates, e := s.receiptDates(ctx, str(o, "id"), str(c, "id"))
	if e != nil {
		return nil, e
	}
	mode := str(v, "receipt_mode")
	if mode == "" {
		mode = "all"
	}
	rows = receiptRows(rows, str(c, "id"), mode, cents(v, "receipt_limit"))
	if len(rows) == 0 {
		return nil, fmt.Errorf("nenhuma peça bipada neste pedido para o cliente")
	}
	old := revision(v)
	v["revision"] = old + 1
	v["status"] = "building"
	v["build_until"] = time.Now().UTC().Add(120 * time.Second).Format(time.RFC3339Nano)
	v["client_id"] = str(choice, "client_id")
	v["customer_name"] = str(c, "name")
	v["order_name"] = str(o, "name")
	v["order_id"] = str(choice, "order_id")
	v["matched_item_ids"] = choice["matched_item_ids"]
	v["snapshot_id"] = uuid()
	v["public_token"] = newID() + newID()
	if e = s.DB.Atomic(ctx, []Change{{Table: s.Logs, Item: v, Revision: old}}); e != nil {
		return nil, e
	}
	snapshotID := str(v, "snapshot_id")
	header := logRecord("SNAPSHOT#"+snapshotID, "META", "print_snapshot", user)
	header["order_items_revision"] = cents(o, "items_revision")
	header["order_pricing_revision"] = cents(o, "pricing_revision")
	header["installments"], header["receipt_mode"] = installments, mode
	merge(header, dates)
	header["schedule_fingerprint"] = scheduleFingerprint(dates)
	merge(header, Record{"document_id": snapshotID, "verification_id": str(v, "verification_id"), "customer_name": str(c, "name"), "neighborhood": str(c, "neighborhood"), "order_name": str(o, "name"), "order_id": str(o, "id"), "barcode": str(v, "ean")})
	items := []Record{header}
	descriptions := map[string]string{}
	prices := s.prices(ctx)
	for position, r := range rows {
		if str(r, "client_id") != str(c, "id") {
			continue
		}
		item, err := s.receiptItem(ctx, r, prices, descriptions, str(v, "kind") == "order")
		if err != nil {
			return nil, err
		}
		item["receipt_position"] = position
		merge(item, Record{"pk": "SNAPSHOT#" + snapshotID, "sk": "ITEM#" + str(r, "id"), "entity_type": "snapshot_item"})
		items = append(items, item)
	}
	if len(items) == 1 {
		return nil, fmt.Errorf("pedido sem itens para o cliente")
	}
	if e = s.DB.BatchPut(ctx, s.Logs, items); e != nil {
		return nil, e
	}
	link := logRecord("PUBLIC#"+digest([]byte(str(v, "public_token"))), "META", "public_order", user)
	link["snapshot_id"] = snapshotID
	link["verification_record_id"] = id
	link["revoked"] = false
	old = revision(v)
	v["revision"] = old + 1
	v["status"] = "ready"
	delete(v, "build_until")
	if e = s.DB.Atomic(ctx, []Change{{Table: s.Logs, Item: v, Revision: old}, {Table: s.Logs, Item: link, Create: true}, {Table: s.Orders, Item: o, Revision: revision(o)}, s.logChange("selected", id, user, Record{"order_id": str(o, "id"), "client_id": str(c, "id")})}); e != nil {
		return nil, e
	}
	return s.verificationResponse(ctx, v)
}

// Updating a neighborhood changes the customer and this QR document together.
func (s Service) UpdatePrintingNeighborhood(ctx context.Context, id string, in Record, user string) (Record, error) {
	value, ok := in["neighborhood"].(string)
	if !ok || len(value) > 2000 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return nil, fmt.Errorf("bairro inválido")
	}
	value = strings.TrimSpace(value)
	v, e := s.DB.Get(ctx, s.Logs, "VERIFY#"+id, "META")
	if e != nil {
		return nil, e
	}
	if v == nil || str(v, "created_by") != user || str(v, "status") != "ready" {
		return nil, fmt.Errorf("verificação não disponível")
	}
	c, e := s.DB.Get(ctx, s.Customers, "CLIENT#"+str(v, "client_id"), "META")
	if e != nil {
		return nil, e
	}
	h, e := s.DB.Get(ctx, s.Logs, "SNAPSHOT#"+str(v, "snapshot_id"), "META")
	if e != nil {
		return nil, e
	}
	if c == nil || h == nil {
		return nil, fmt.Errorf("cliente ou documento não encontrado")
	}
	cr, hr := revision(c), revision(h)
	c["neighborhood"] = value
	c["updated_at"] = now()
	c["updated_by"] = user
	c["revision"] = cr + 1
	if value == "" && str(c, "status") == "complete" {
		c["status"] = "draft"
	}
	h["neighborhood"] = value
	h["updated_at"] = now()
	h["revision"] = hr + 1
	if e = s.DB.Atomic(ctx, []Change{
		{Table: s.Customers, Item: c, Revision: cr},
		{Table: s.Logs, Item: h, Revision: hr},
		s.logChange("neighborhood_updated", id, user, Record{"client_id": str(v, "client_id"), "order_id": str(v, "order_id")}),
	}); e != nil {
		return nil, e
	}
	return s.verificationResponse(ctx, v)
}

func addLabelProduct(doc, v Record, itemID string) {
	if str(doc, "kind") != "label" {
		return
	}
	b, _ := json.Marshal(v["matched_item_ids"])
	var ids []string
	_ = json.Unmarshal(b, &ids)
	items := records(doc["items"])
	for _, id := range ids {
		if itemID != "" && id != itemID {
			continue
		}
		for _, item := range items {
			if str(item, "id") == id {
				doc["product"] = safePrintItem(item)
				return
			}
		}
	}
}
func (s Service) snapshot(ctx context.Context, id string, includeReceiptPrices bool) (Record, error) {
	h, e := s.DB.Get(ctx, s.Logs, "SNAPSHOT#"+id, "META")
	if e != nil {
		return nil, e
	}
	if h == nil {
		return nil, fmt.Errorf("documento não encontrado")
	}
	rows, e := all(ctx, s.DB, s.Logs, "", "SNAPSHOT#"+id, "ITEM#")
	if e != nil {
		return nil, e
	}
	sort.SliceStable(rows, func(i, j int) bool { return cents(rows[i], "receipt_position") < cents(rows[j], "receipt_position") })
	keys := []Record{}
	for _, r := range rows {
		sk, err := itemSK(str(r, "id"))
		if err != nil {
			return nil, err
		}
		keys = append(keys, Record{"pk": "ORDER#" + str(h, "order_id"), "sk": sk})
	}
	current, e := s.DB.BatchGet(ctx, s.Orders, keys)
	if e != nil {
		return nil, e
	}
	state := map[string]Record{}
	for _, r := range current {
		state[str(r, "id")] = r
	}
	items := []Record{}
	checked := 0
	var total int64
	prices := s.prices(ctx)
	for _, r := range rows {
		item := safePrintItem(r)
		live := state[str(r, "id")]
		if includeReceiptPrices {
			fields := Record{"barcode": str(r, "barcode"), "sale_price_cents": cents(r, "sale_price_cents")}
			if _, exists := r["sale_price_cents"]; !exists {
				// Older snapshots have no receipt prices. Resolve from the original
				// ordered unit rather than assuming that a missing price means zero.
				if live == nil {
					return nil, fmt.Errorf("valor de venda indisponível; busque o pedido novamente")
				}
				fields, e = prices.receiptFields(live)
				if e != nil {
					return nil, e
				}
			}
			merge(item, fields)
			total += cents(fields, "sale_price_cents")
		}
		item["bipado"] = live["bipado"] == true
		item["bipado_at"] = str(live, "bipado_at")
		if item["bipado"] == true {
			checked++
		}
		items = append(items, item)
	}
	out := Record{}
	for _, k := range []string{"document_id", "verification_id", "customer_name", "neighborhood", "order_name", "barcode", "created_at"} {
		out[k] = str(h, k)
	}
	out["items"] = items
	out["checked_count"] = checked
	out["total_count"] = len(items)
	if includeReceiptPrices {
		out["total_sale_price_cents"] = total
		out["installments"] = installmentCount(h["installments"])
		out["receipt_mode"] = str(h, "receipt_mode")
		if err := addInstallmentSchedule(out, h); err != nil {
			return nil, err
		}
	}
	return out, nil
}
func (s Service) PublicOrder(ctx context.Context, token string) (Record, error) {
	if !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(token) {
		return nil, fmt.Errorf("pedido indisponível")
	}
	r, e := s.DB.Get(ctx, s.Logs, "PUBLIC#"+digest([]byte(token)), "META")
	if e != nil {
		return nil, e
	}
	if r == nil || r["revoked"] == true {
		return nil, fmt.Errorf("pedido indisponível")
	}
	return s.snapshot(ctx, str(r, "snapshot_id"), false)
}
func itemSK(id string) (string, error) {
	p := strings.SplitN(id, "-", 2)
	if len(p) != 2 || !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(p[0]) || !regexp.MustCompile(`^[0-9]{6}$`).MatchString(p[1]) {
		return "", fmt.Errorf("item inválido")
	}
	return "ITEM#" + p[0] + "#" + p[1], nil
}
func (s Service) PreparePrint(ctx context.Context, vid string, in Record, user string) (Record, error) {
	if str(in, "request_id") == "" || len(str(in, "request_id")) > 80 {
		return nil, fmt.Errorf("request_id obrigatório")
	}
	pid := digest([]byte(user + "#print#" + str(in, "request_id")))[:32]
	inputKey := vid + "#" + str(in, "transport") + "#" + str(in, "device_id") + "#" + str(in, "item_id") + fmt.Sprint(in["reprint"] == true)
	if in["allow_reprint"] == true {
		inputKey += "#allow_reprint"
	}
	fp := digest([]byte(inputKey))
	existing, e := s.DB.Get(ctx, s.Logs, "PRINT#"+pid, "META")
	if e != nil {
		return nil, e
	}
	if existing != nil {
		if str(existing, "verification_record_id") != vid || str(existing, "input_fingerprint") != fp {
			return nil, ErrConflict
		}
		return s.printResponse(ctx, existing)
	}
	v, e := s.DB.Get(ctx, s.Logs, "VERIFY#"+vid, "META")
	if e != nil {
		return nil, e
	}
	if v == nil || str(v, "created_by") != user || str(v, "status") != "ready" {
		return nil, fmt.Errorf("verificação não disponível")
	}
	link, e := s.DB.Get(ctx, s.Logs, "PUBLIC#"+digest([]byte(str(v, "public_token"))), "META")
	if e != nil {
		return nil, e
	}
	if link == nil || link["revoked"] == true {
		return nil, fmt.Errorf("QR público revogado; faça uma nova verificação")
	}
	orderCondition, e := s.printOrderCondition(ctx, v)
	if e != nil {
		return nil, e
	}
	orderCondition.Item["revision"] = orderCondition.Revision + 1
	if str(in, "transport") != "mock" && str(in, "transport") != "windows" && str(in, "transport") != "usb" {
		return nil, fmt.Errorf("transporte inválido")
	}
	p := logRecord("PRINT#"+pid, "META", "print_attempt", user)
	p["input_fingerprint"] = fp
	p["customer_name"] = str(v, "customer_name")
	p["order_name"] = str(v, "order_name")
	p["ean"] = str(v, "ean")
	merge(p, Record{"id": pid, "verification_record_id": vid, "verification_id": str(v, "verification_id"), "snapshot_id": str(v, "snapshot_id"), "kind": str(v, "kind"), "order_id": str(v, "order_id"), "client_id": str(v, "client_id"), "transport": str(in, "transport"), "device_id": str(in, "device_id"), "reprint": in["reprint"] == true, "status": "prepared", "g1pk": "PRINTS", "g1sk": now() + "#" + pid})
	changes := []Change{{Table: s.Logs, Item: p, Create: true}, orderCondition}
	if str(v, "kind") == "label" {
		b, _ := json.Marshal(v["matched_item_ids"])
		var ids []string
		_ = json.Unmarshal(b, &ids)
		var target, checked Record
		hasPending := false
		for _, id := range ids {
			if in["reprint"] == true && id != str(in, "item_id") {
				continue
			}
			sk, er := itemSK(id)
			if er != nil {
				return nil, er
			}
			r, er := s.DB.Get(ctx, s.Orders, "ORDER#"+str(v, "order_id"), sk)
			if er != nil {
				return nil, er
			}
			if r == nil || str(r, "client_id") != str(v, "client_id") {
				continue
			}
			if r["bipado"] != true {
				hasPending = true
			}
			if in["reprint"] == true {
				if r["bipado"] == true {
					target = r
					break
				}
			} else if r["bipado"] != true && str(r, "reservation_id") == "" {
				target = r
				break
			} else if in["allow_reprint"] == true && r["bipado"] == true && str(r, "reservation_id") == "" && checked == nil {
				checked = r
			}
		}
		if target == nil && checked != nil && !hasPending {
			target = checked
			p["reprint"] = true
		}
		if target == nil {
			return nil, fmt.Errorf("nenhuma unidade disponível; confira as reservas ou use reimpressão de uma unidade já bipada")
		}
		p["item_id"] = str(target, "id")
		if p["reprint"] != true && str(in, "transport") != "mock" {
			old := revision(target)
			target["revision"] = old + 1
			target["reservation_id"] = pid
			changes = append(changes, Change{Table: s.Orders, Item: target, Revision: old})
		}
	}
	changes = append(changes, s.logChange("print_prepared", pid, user, Record{"verification_record_id": vid, "order_id": str(v, "order_id"), "item_id": str(p, "item_id")}))
	if e = s.DB.Atomic(ctx, changes); e != nil {
		return nil, e
	}
	return s.printResponse(ctx, p)
}
func (s Service) printResponse(ctx context.Context, p Record) (Record, error) {
	v, e := s.DB.Get(ctx, s.Logs, "VERIFY#"+str(p, "verification_record_id"), "META")
	if e != nil {
		return nil, e
	}
	doc, e := s.snapshot(ctx, str(p, "snapshot_id"), str(p, "kind") == "order")
	if e != nil {
		return nil, e
	}
	doc["qr_content"] = strings.TrimRight(s.SiteURL, "/") + "/pedido-publico/" + str(v, "public_token")
	doc["kind"] = str(p, "kind")
	doc["printed_at"] = now()
	doc["item_id"] = str(p, "item_id")
	doc["reprint"] = p["reprint"] == true
	addLabelProduct(doc, v, str(p, "item_id"))
	return Record{"print_id": str(p, "id"), "status": str(p, "status"), "document": doc}, nil
}
func (s Service) FinishPrint(ctx context.Context, id string, in Record, user string) (Record, error) {
	p, e := s.DB.Get(ctx, s.Logs, "PRINT#"+id, "META")
	if e != nil {
		return nil, e
	}
	if p == nil || (str(p, "created_by") != user && strings.TrimSpace(str(in, "resolution_reason")) == "") {
		return nil, fmt.Errorf("impressão não encontrada")
	}
	status := str(in, "status")
	if len(str(in, "resolution_reason")) > 1000 || len(str(in, "spooler_id")) > 200 {
		return nil, fmt.Errorf("resolução inválida")
	}
	if status != "sent_spooler" && status != "sent_device" && status != "simulated" && status != "failed" && status != "uncertain" {
		return nil, fmt.Errorf("resultado inválido")
	}
	if str(p, "status") == status {
		return Record{"print_id": id, "status": status}, nil
	}
	if str(p, "status") != "prepared" && str(p, "status") != "uncertain" {
		return nil, ErrConflict
	}
	transport := str(p, "transport")
	if (status == "simulated" && transport != "mock") || (status == "sent_spooler" && transport != "windows") || (status == "sent_device" && transport != "usb") {
		return nil, fmt.Errorf("resultado incompatível com o transporte")
	}
	printed := str(in, "printed_at")
	t, e := time.Parse(time.RFC3339Nano, printed)
	if e != nil || t.After(time.Now().Add(5*time.Minute)) {
		return nil, fmt.Errorf("data da impressão inválida")
	}
	old := revision(p)
	p["revision"] = old + 1
	p["status"] = status
	p["printed_at"] = printed
	p["received_at"] = now()
	p["spooler_id"] = str(in, "spooler_id")
	if reason := strings.TrimSpace(str(in, "resolution_reason")); reason != "" {
		p["resolution_reason"] = reason
		p["resolved_by"] = user
	}
	changes := []Change{{Table: s.Logs, Item: p, Revision: old}}
	if str(p, "kind") == "label" && p["reprint"] != true && transport != "mock" {
		sk, er := itemSK(str(p, "item_id"))
		if er != nil {
			return nil, er
		}
		r, er := s.DB.Get(ctx, s.Orders, "ORDER#"+str(p, "order_id"), sk)
		if er != nil {
			return nil, er
		}
		if r == nil || str(r, "reservation_id") != id {
			return nil, ErrConflict
		}
		rev := revision(r)
		r["revision"] = rev + 1
		if status == "sent_spooler" || status == "sent_device" {
			r["bipado"] = true
			r["bipado_at"] = printed
			r["bipado_received_at"] = now()
			r["bipado_by"] = user
			r["verification_id"] = str(p, "verification_id")
			r["print_id"] = id
		}
		if status != "uncertain" {
			delete(r, "reservation_id")
		}
		changes = append(changes, Change{Table: s.Orders, Item: r, Revision: rev})
	}
	changes = append(changes, s.logChange("print_"+status, id, user, Record{"order_id": str(p, "order_id"), "client_id": str(p, "client_id"), "item_id": str(p, "item_id"), "printed_at": printed, "spooler_id": str(in, "spooler_id")}))
	if e = s.DB.Atomic(ctx, changes); e != nil {
		return nil, e
	}
	return Record{"print_id": id, "status": status}, nil
}
func (s Service) UncheckItem(ctx context.Context, in Record, user string) (Record, error) {
	reason := strings.TrimSpace(str(in, "reason"))
	if reason == "" || len(reason) > 1000 {
		return nil, fmt.Errorf("informe o motivo (até 1000 caracteres)")
	}
	sk, e := itemSK(str(in, "item_id"))
	if e != nil {
		return nil, e
	}
	r, e := s.DB.Get(ctx, s.Orders, "ORDER#"+str(in, "order_id"), sk)
	if e != nil {
		return nil, e
	}
	if r == nil || str(r, "entity_type") != "manual_item" {
		return nil, fmt.Errorf("item não encontrado")
	}
	if str(r, "reservation_id") != "" {
		return nil, ErrConflict
	}
	old := revision(r)
	r["revision"] = old + 1
	r["bipado"] = false
	for _, k := range []string{"bipado_at", "bipado_received_at", "bipado_by", "verification_id", "print_id"} {
		delete(r, k)
	}
	e = s.DB.Atomic(ctx, []Change{{Table: s.Orders, Item: r, Revision: old}, s.logChange("item_unchecked", str(in, "item_id"), user, Record{"order_id": str(in, "order_id"), "reason": reason})})
	return safePrintItem(r), e
}
func (s Service) RevokePublic(ctx context.Context, id, user string) (Record, error) {
	v, e := s.DB.Get(ctx, s.Logs, "VERIFY#"+id, "META")
	if e != nil {
		return nil, e
	}
	if v == nil || str(v, "public_token") == "" {
		return nil, fmt.Errorf("link não encontrado")
	}
	r, e := s.DB.Get(ctx, s.Logs, "PUBLIC#"+digest([]byte(str(v, "public_token"))), "META")
	if e != nil {
		return nil, e
	}
	if r == nil {
		return nil, fmt.Errorf("link não encontrado")
	}
	rev := revision(r)
	r["revision"] = rev + 1
	r["revoked"] = true
	e = s.DB.Atomic(ctx, []Change{{Table: s.Logs, Item: r, Revision: rev}, s.logChange("public_revoked", id, user, Record{})})
	return Record{"revoked": true}, e
}

// receiptItem supplies identical item descriptions, barcodes and sale prices to
// authenticated exports and newly prepared full-order print documents.
func (s Service) receiptItem(ctx context.Context, r Record, prices *pricing, descriptions map[string]string, includePrices bool) (Record, error) {
	item := safePrintItem(r)
	vk := variant(str(r, "code"), str(r, "size"), str(r, "color"))
	desc, ok := descriptions[vk]
	if manual := str(r, "description"); str(r, "source") == "manual_entry" && manual != "" {
		desc, ok = manual, true
	}
	if !ok {
		notes, er := s.invoiceMatches(ctx, r)
		if er != nil {
			return nil, er
		}
		if len(notes) > 0 {
			desc = str(notes[0], "xProd")
		}
		if desc == "" {
			catalog, err := all(ctx, s.DB, s.Products, "product-id", str(r, "code"), "")
			if err != nil {
				return nil, err
			}
			for _, p := range catalog {
				if str(p, "collection_key") == str(r, "collection_key") {
					desc = str(p, "description")
					if desc == "" {
						desc = str(p, "name")
					}
					if desc != "" {
						break
					}
				}
			}
		}
		if desc == "" {
			desc = "Descrição não cadastrada"
		}
		descriptions[vk] = desc
	}
	item["description"] = desc
	if includePrices {
		fields, err := prices.receiptFields(r)
		if err != nil {
			return nil, err
		}
		merge(item, fields)
	}
	return item, nil
}
