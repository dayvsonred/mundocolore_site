package danfe

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
)

// A merge keeps the original unit keys, import provenance and snapshots. Work is
// checkpointed in small transactions; affected customers/orders remain locked
// until every page has been moved. A browser can resume the same operation.
type MergeCustomersRequest struct {
	ClientIDs       []string          `json:"client_ids"`
	TargetID        string            `json:"target_id"`
	SettingsSources map[string]string `json:"settings_sources"`
	DryRun          bool              `json:"dry_run"`
	PreviewToken    string            `json:"preview_token"`
	RequestID       string            `json:"request_id"`
}

func operationAvailable(r Record) error {
	if id := str(r, "merge_operation_id"); id != "" {
		return fmt.Errorf("unificação em andamento (%s); retome a operação na lista de clientes: %w", id, ErrConflict)
	}
	if str(r, "merged_into") != "" {
		return fmt.Errorf("cliente unificado; abra a destinatária dos pedidos: %w", ErrConflict)
	}
	return nil
}

func (s Service) activeCustomer(ctx context.Context, id string) (Record, error) {
	seen := map[string]bool{}
	for depth := 0; depth < 50; depth++ {
		if seen[id] {
			return nil, fmt.Errorf("vínculo de clientes inválido")
		}
		seen[id] = true
		c, err := s.DB.Get(ctx, s.Customers, "CLIENT#"+id, "META")
		if err != nil {
			return nil, err
		}
		if c == nil {
			return nil, fmt.Errorf("cliente não encontrado")
		}
		if next := str(c, "merged_into"); next != "" {
			id = next
			continue
		}
		if err = operationAvailable(c); err != nil {
			return nil, err
		}
		return c, nil
	}
	return nil, fmt.Errorf("vínculo de clientes excedeu o limite")
}

func (s Service) mergePreview(ctx context.Context, in MergeCustomersRequest) (Record, []Record, []Record, error) {
	if len(in.ClientIDs) < 2 || len(in.ClientIDs) > 20 {
		return nil, nil, nil, fmt.Errorf("selecione entre 2 e 20 clientes por unificação")
	}
	ids := append([]string{}, in.ClientIDs...)
	sort.Strings(ids)
	clients, orders := []Record{}, []Record{}
	seen := map[string]bool{}
	byOrder := map[string]map[string][]Record{}
	signatures := []Record{}
	summaries := []Record{}
	totalCount := 0
	baseRows := map[string][]Record{}
	for _, id := range ids {
		if id == "" || seen[id] {
			return nil, nil, nil, fmt.Errorf("cliente inválido ou repetido")
		}
		seen[id] = true
		c, err := s.DB.Get(ctx, s.Customers, "CLIENT#"+id, "META")
		if err != nil {
			return nil, nil, nil, err
		}
		if c == nil {
			return nil, nil, nil, fmt.Errorf("cliente não encontrado")
		}
		if err = operationAvailable(c); err != nil {
			return nil, nil, nil, err
		}
		if cents(c, "import_lease_until") > time.Now().Unix() {
			return nil, nil, nil, fmt.Errorf("aguarde a importação de %s", str(c, "name"))
		}
		clients = append(clients, c)
		orderIDs, err := s.trackedCustomerOrders(ctx, c)
		if err != nil {
			return nil, nil, nil, err
		}
		rows := []Record{}
		for _, oid := range orderIDs {
			allRows, ok := baseRows[oid]
			if !ok {
				allRows, err = all(ctx, s.DB, s.Orders, "", "ORDER#"+oid, "ITEM#")
				if err != nil {
					return nil, nil, nil, err
				}
				allRows, err = s.committed(ctx, allRows)
				if err != nil {
					return nil, nil, nil, err
				}
				baseRows[oid] = allRows
			}
			for _, r := range allRows {
				if str(r, "client_id") == id {
					rows = append(rows, r)
				}
			}
		}
		for _, r := range rows {
			if str(r, "reservation_id") != "" {
				return nil, nil, nil, fmt.Errorf("%s possui impressão pendente no pedido %s, item %s / %s / %s; resolva antes de unificar", str(c, "name"), str(r, "order_name"), str(r, "code"), str(r, "color"), str(r, "size"))
			}
			oid := str(r, "order_id")
			if byOrder[oid] == nil {
				byOrder[oid] = map[string][]Record{}
			}
			byOrder[oid][id] = append(byOrder[oid][id], r)
			signatures = append(signatures, Record{"id": str(r, "id"), "order_id": oid, "revision": revision(r), "client_id": id})
		}
		summaries = append(summaries, Record{"id": id, "name": str(c, "name"), "item_count": len(rows)})
		totalCount += len(rows)
	}
	if !seen[in.TargetID] {
		return nil, nil, nil, fmt.Errorf("escolha uma das clientes selecionadas como destinatária")
	}
	orderIDs := []string{}
	for oid, groups := range byOrder {
		for cid := range groups {
			if cid != in.TargetID {
				orderIDs = append(orderIDs, oid)
				break
			}
		}
	}
	sort.Strings(orderIDs)
	// Locks, checkpoint and audit must fit a single transaction. The unit count
	// itself is unbounded and processed by AdvanceCustomerMerge in pages.
	if len(orderIDs) > 60 {
		return nil, nil, nil, fmt.Errorf("há mais de 60 grupos de pedidos; unifique menos clientes por vez")
	}
	settings := Record{}
	conflicts := []Record{}
	orderSummaries := []Record{}
	for _, oid := range orderIDs {
		o, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
		if err != nil {
			return nil, nil, nil, err
		}
		if o == nil {
			return nil, nil, nil, fmt.Errorf("pedido não encontrado")
		}
		if err = operationAvailable(o); err != nil {
			return nil, nil, nil, err
		}
		if cents(o, "import_lease_until") > time.Now().Unix() {
			return nil, nil, nil, fmt.Errorf("aguarde a importação do pedido %s", str(o, "name"))
		}
		imports, err := all(ctx, s.DB, s.Orders, "", "ORDER#"+oid, "IMPORT#")
		if err != nil {
			return nil, nil, nil, err
		}
		for _, batch := range imports {
			if str(batch, "status") != "complete" {
				return nil, nil, nil, fmt.Errorf("conclua a importação pendente do pedido %s antes de unificar", str(o, "name"))
			}
		}
		orders = append(orders, o)
		options := []Record{}
		different := map[string]bool{}
		count := 0
		for _, c := range clients {
			cid := str(c, "id")
			rows := byOrder[oid][cid]
			if len(rows) == 0 {
				continue
			}
			count += len(rows)
			n, err := s.receiptInstallments(ctx, oid, cid, rows)
			if err != nil {
				return nil, nil, nil, err
			}
			dates, err := s.receiptDates(ctx, oid, cid)
			if err != nil {
				return nil, nil, nil, err
			}
			option := Record{"client_id": cid, "client_name": str(c, "name"), "installments": n, "installment_start_date": str(dates, "installment_start_date"), "fixed_due_day": dates["fixed_due_day"] == true}
			b, _ := json.Marshal(Record{"count": n, "date": option["installment_start_date"], "fixed": option["fixed_due_day"]})
			different[string(b)] = true
			options = append(options, option)
		}
		choice := in.SettingsSources[oid]
		chosen := options[0]
		for _, option := range options {
			if str(option, "client_id") == in.TargetID && choice == "" {
				chosen = option
			}
			if str(option, "client_id") == choice {
				chosen = option
			}
		}
		if choice != "" && str(chosen, "client_id") != choice {
			return nil, nil, nil, fmt.Errorf("origem de parcelamento inválida")
		}
		if len(different) > 1 {
			conflicts = append(conflicts, Record{"order_id": oid, "order_name": str(o, "name"), "options": options, "resolved": choice != ""})
		}
		settings[oid] = chosen
		orderSummaries = append(orderSummaries, Record{"order_id": oid, "order_name": str(o, "name"), "item_count": count, "settings": chosen})
	}
	if len(orderIDs) == 0 {
		return nil, nil, nil, fmt.Errorf("as clientes de origem não possuem itens para transferir")
	}
	sort.Slice(signatures, func(i, j int) bool {
		return str(signatures[i], "order_id")+str(signatures[i], "id") < str(signatures[j], "order_id")+str(signatures[j], "id")
	})
	b, _ := json.Marshal(Record{"clients": clients, "orders": orders, "items": signatures, "target": in.TargetID, "settings": settings})
	return Record{"clients": summaries, "orders": orderSummaries, "settings": settings, "item_count": totalCount, "conflicts": conflicts, "preview_token": digest(b)}, clients, orders, nil
}

func (s Service) MergeCustomers(ctx context.Context, in MergeCustomersRequest, user string) (Record, error) {
	if user == "" {
		return nil, fmt.Errorf("faça login novamente")
	}
	if !in.DryRun && (len(in.RequestID) < 8 || len(in.RequestID) > 80) {
		return nil, fmt.Errorf("identificador da operação obrigatório")
	}
	id := digest([]byte(user + "#customer-merge#" + in.RequestID))
	if !in.DryRun {
		existing, err := s.DB.Get(ctx, s.Customers, "MERGE#"+id, "META")
		if err != nil {
			return nil, err
		}
		if existing != nil {
			b, _ := json.Marshal(Record{"clients": in.ClientIDs, "target": in.TargetID, "sources": in.SettingsSources})
			if str(existing, "input_hash") != digest(b) {
				return nil, ErrConflict
			}
			return public(existing), nil
		}
	}
	preview, clients, orders, err := s.mergePreview(ctx, in)
	if err != nil {
		return nil, err
	}
	if in.DryRun {
		return preview, nil
	}
	if in.PreviewToken == "" || in.PreviewToken != str(preview, "preview_token") {
		return nil, fmt.Errorf("os dados mudaram; confira a unificação novamente: %w", ErrConflict)
	}
	for _, conflict := range records(preview["conflicts"]) {
		if conflict["resolved"] != true {
			return nil, fmt.Errorf("escolha o parcelamento e as datas para cada pedido em conflito")
		}
	}
	input, _ := json.Marshal(Record{"clients": in.ClientIDs, "target": in.TargetID, "sources": in.SettingsSources})
	job := record("MERGE#"+id, "META", "customer_merge")
	merge(job, Record{"id": id, "target_id": in.TargetID, "client_ids": in.ClientIDs, "orders": preview["orders"], "settings": preview["settings"], "status": "processing", "position": 0, "cursor": "", "moved_count": 0, "created_by": user, "input_hash": digest(input), "revision": 1})
	changes := []Change{{Table: s.Customers, Item: job, Create: true}}
	for _, c := range clients {
		old := revision(c)
		c["revision"] = old + 1
		c["merge_operation_id"] = id
		changes = append(changes, Change{Table: s.Customers, Item: c, Revision: old})
	}
	for _, o := range orders {
		old := revision(o)
		o["revision"] = old + 1
		o["items_revision"] = cents(o, "items_revision") + 1
		o["items_updated_at"] = now()
		o["merge_operation_id"] = id
		changes = append(changes, Change{Table: s.Orders, Item: o, Revision: old})
	}
	changes = append(changes, s.logChange("customer_merge_started", id, user, Record{"target_id": in.TargetID, "client_ids": in.ClientIDs}))
	if err = s.DB.Atomic(ctx, changes); err != nil {
		return nil, err
	}
	return public(job), nil
}

func stringList(value interface{}) []string {
	b, _ := json.Marshal(value)
	out := []string{}
	_ = json.Unmarshal(b, &out)
	return out
}

func (s Service) CustomerMerge(ctx context.Context, id, user string, advance bool) (Record, error) {
	if user == "" {
		return nil, fmt.Errorf("faça login novamente")
	}
	job, err := s.DB.Get(ctx, s.Customers, "MERGE#"+id, "META")
	if err != nil {
		return nil, err
	}
	if job == nil {
		return nil, fmt.Errorf("unificação não encontrada")
	}
	if !advance || str(job, "status") == "complete" {
		return public(job), nil
	}
	target, err := s.DB.Get(ctx, s.Customers, "CLIENT#"+str(job, "target_id"), "META")
	if err != nil {
		return nil, err
	}
	if target == nil || str(target, "merge_operation_id") != id {
		return nil, ErrConflict
	}
	orders := records(job["orders"])
	position := int(cents(job, "position"))
	oldJob := revision(job)
	changes := []Change{}
	if position < len(orders) {
		oid := str(orders[position], "order_id")
		o, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
		if err != nil {
			return nil, err
		}
		if str(o, "merge_operation_id") != id {
			return nil, ErrConflict
		}
		rows, next, err := s.DB.Page(ctx, s.Orders, "", "ORDER#"+oid, "ITEM#", 80, str(job, "cursor"))
		if err != nil {
			return nil, err
		}
		sources := map[string]bool{}
		for _, cid := range stringList(job["client_ids"]) {
			if cid != str(job, "target_id") {
				sources[cid] = true
			}
		}
		for _, r := range rows {
			if !sources[str(r, "client_id")] {
				continue
			}
			if str(r, "reservation_id") != "" {
				return nil, fmt.Errorf("impressão pendente; resolva antes de retomar: %w", ErrConflict)
			}
			old := revision(r)
			if str(r, "original_client_id") == "" {
				r["original_client_id"] = str(r, "client_id")
			}
			r["client_id"], r["client_name"] = str(target, "id"), str(target, "name")
			r["g2pk"] = "CLIENT#" + str(target, "id")
			r["revision"] = old + 1
			r["updated_at"], r["updated_by"], r["merge_id"] = now(), user, id
			changes = append(changes, Change{Table: s.Orders, Item: r, Revision: old, OperationID: id})
			job["moved_count"] = cents(job, "moved_count") + 1
		}
		if str(job, "cursor") == "" {
			var settings map[string]Record
			b, _ := json.Marshal(job["settings"])
			_ = json.Unmarshal(b, &settings)
			chosen := settings[oid]
			r, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "CLIENT#"+str(target, "id"))
			if err != nil {
				return nil, err
			}
			old, create := revision(r), r == nil
			if create {
				r = record("ORDER#"+oid, "CLIENT#"+str(target, "id"), "receipt_settings")
			}
			merge(r, Record{"order_id": oid, "client_id": str(target, "id"), "installments": chosen["installments"], "installment_start_date": chosen["installment_start_date"], "fixed_due_day": chosen["fixed_due_day"], "merge_preserve_dates": true, "revision": old + 1, "updated_at": now(), "updated_by": user})
			changes = append(changes, Change{Table: s.Orders, Item: r, Create: create, Revision: old, OperationID: id})
		}
		job["cursor"] = next
		if next == "" {
			job["position"] = position + 1
		}
		changes = append(changes, Change{Table: s.Orders, Item: o, Revision: revision(o), OperationID: id})
	} else {
		for _, cid := range stringList(job["client_ids"]) {
			c, err := s.DB.Get(ctx, s.Customers, "CLIENT#"+cid, "META")
			if err != nil {
				return nil, err
			}
			if str(c, "merge_operation_id") != id {
				return nil, ErrConflict
			}
			old := revision(c)
			delete(c, "merge_operation_id")
			c["revision"] = old + 1
			c["updated_at"], c["updated_by"] = now(), user
			if cid != str(target, "id") {
				c["merged_into"] = str(target, "id")
				c["merged_at"] = now()
			} else {
				ids, err := s.trackedCustomerOrders(ctx, c)
				if err != nil {
					return nil, err
				}
				for _, entry := range orders {
					ids = append(ids, str(entry, "order_id"))
				}
				c["order_ids"] = uniqueStrings(ids)
				c["order_ids_complete"] = true
				contactSources := stringList(c["billing_contact_sources"])
				for _, sourceID := range stringList(job["client_ids"]) {
					if sourceID == cid {
						continue
					}
					source, err := s.DB.Get(ctx, s.Customers, "CLIENT#"+sourceID, "META")
					if err != nil {
						return nil, err
					}
					contactSources = append(contactSources, sourceID)
					contactSources = append(contactSources, stringList(source["billing_contact_sources"])...)
				}
				c["billing_contact_sources"] = uniqueStrings(contactSources)
			}
			changes = append(changes, Change{Table: s.Customers, Item: c, Revision: old, OperationID: id})
		}
		for _, entry := range orders {
			o, err := s.DB.Get(ctx, s.Orders, "ORDER#"+str(entry, "order_id"), "META")
			if err != nil {
				return nil, err
			}
			if str(o, "merge_operation_id") != id {
				return nil, ErrConflict
			}
			old := revision(o)
			delete(o, "merge_operation_id")
			o["revision"] = old + 1
			changes = append(changes, Change{Table: s.Orders, Item: o, Revision: old, OperationID: id})
		}
		job["status"] = "complete"
		job["completed_at"] = now()
		changes = append(changes, s.logChange("customers_merged", id, user, Record{"target_id": str(target, "id"), "client_ids": job["client_ids"], "moved_count": job["moved_count"]}))
	}
	job["revision"] = oldJob + 1
	job["updated_at"] = now()
	changes = append(changes, Change{Table: s.Customers, Item: job, Revision: oldJob})
	if err = s.DB.Atomic(ctx, changes); err != nil {
		return nil, err
	}
	return public(job), nil
}

// The import lease and the merge lock share the order revision. Imports started
// before a merge must finish (or be retried) before the order can be transferred.
func (s Service) beginManualImport(ctx context.Context, oid, owner string) (func(), error) {
	o, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
	if err != nil {
		return nil, err
	}
	if err = operationAvailable(o); err != nil {
		return nil, err
	}
	if cents(o, "import_lease_until") > time.Now().Unix() {
		return nil, ErrConflict
	}
	old := revision(o)
	o["revision"] = old + 1
	o["import_owner"] = owner
	o["import_lease_until"] = time.Now().Unix() + 120
	if err = s.DB.Atomic(ctx, []Change{{Table: s.Orders, Item: o, Revision: old}}); err != nil {
		return nil, err
	}
	return func() {
		current, e := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
		if e != nil || str(current, "import_owner") != owner {
			return
		}
		old := revision(current)
		delete(current, "import_owner")
		delete(current, "import_lease_until")
		current["revision"] = old + 1
		_ = s.DB.Atomic(ctx, []Change{{Table: s.Orders, Item: current, Revision: old}})
	}, nil
}

func cleanManualText(value, label string, max int, required bool) (string, error) {
	value = strings.TrimSpace(value)
	if (required && value == "") || len([]rune(value)) > max || strings.IndexFunc(value, func(r rune) bool {
		if label == "observações" && (r == '\n' || r == '\r' || r == '\t') {
			return false
		}
		return unicode.IsControl(r)
	}) >= 0 {
		return "", fmt.Errorf("%s inválido", label)
	}
	return value, nil
}

func (s Service) leaseImportCustomers(ctx context.Context, rows []Record, owner string) (func(), error) {
	locked := []string{}
	seen := map[string]bool{}
	release := func() {
		for _, cid := range locked {
			c, e := s.DB.Get(ctx, s.Customers, "CLIENT#"+cid, "META")
			if e != nil || str(c, "import_owner") != owner {
				continue
			}
			old := revision(c)
			delete(c, "import_owner")
			delete(c, "import_lease_until")
			c["revision"] = old + 1
			_ = s.DB.Atomic(ctx, []Change{{Table: s.Customers, Item: c, Revision: old}})
		}
	}
	for _, r := range rows {
		cid := str(r, "client_id")
		if seen[cid] {
			continue
		}
		seen[cid] = true
		c, e := s.DB.Get(ctx, s.Customers, "CLIENT#"+cid, "META")
		if e != nil {
			release()
			return nil, e
		}
		if e = operationAvailable(c); e != nil {
			release()
			return nil, e
		}
		if cents(c, "import_lease_until") > time.Now().Unix() {
			release()
			return nil, ErrConflict
		}
		old := revision(c)
		c["revision"] = old + 1
		c["import_owner"] = owner
		c["import_lease_until"] = time.Now().Unix() + 120
		orderIDs, e := s.trackedCustomerOrders(ctx, c)
		if e != nil {
			release()
			return nil, e
		}
		for _, unit := range rows {
			if str(unit, "client_id") == cid {
				orderIDs = append(orderIDs, str(unit, "order_id"))
			}
		}
		c["order_ids"] = uniqueStrings(orderIDs)
		c["order_ids_complete"] = true
		if e = s.DB.Atomic(ctx, []Change{{Table: s.Customers, Item: c, Revision: old}}); e != nil {
			release()
			return nil, e
		}
		locked = append(locked, cid)
	}
	return release, nil
}

func uniqueStrings(values []string) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, v := range values {
		if v != "" && !seen[v] {
			seen[v] = true
			result = append(result, v)
		}
	}
	sort.Strings(result)
	return result
}
