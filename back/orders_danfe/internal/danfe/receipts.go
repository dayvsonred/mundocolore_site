package danfe

import (
	"context"
	"fmt"
	"math/big"
	"sort"
	"time"
)

func positiveInteger(value interface{}, max int64) (int64, error) {
	switch value.(type) {
	case int, int64, float64:
	default:
		return 0, fmt.Errorf("informe um número inteiro positivo")
	}
	r, ok := new(big.Rat).SetString(fmt.Sprint(value))
	if !ok || !r.IsInt() || !r.Num().IsInt64() || r.Sign() <= 0 || r.Num().Int64() > max {
		return 0, fmt.Errorf("informe um número inteiro entre 1 e %d", max)
	}
	return r.Num().Int64(), nil
}

func installmentCount(value interface{}) int64 {
	n, err := positiveInteger(value, 360)
	if err != nil {
		return 3
	}
	return n
}

func (s Service) clientOrderRows(ctx context.Context, oid, cid string) ([]Record, error) {
	rows, err := all(ctx, s.DB, s.Orders, "", "ORDER#"+oid, "ITEM#")
	if err != nil {
		return nil, err
	}
	rows, err = s.committed(ctx, rows)
	if err != nil {
		return nil, err
	}
	out := []Record{}
	for _, r := range rows {
		if str(r, "client_id") == cid {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("pedido sem itens para este cliente")
	}
	return out, nil
}

func (s Service) receiptInstallments(ctx context.Context, oid, cid string, rows []Record) (int64, error) {
	settings, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "CLIENT#"+cid)
	if err != nil {
		return 0, err
	}
	if settings != nil && settings["installments"] != nil {
		return installmentCount(settings["installments"]), nil
	}
	prices := s.prices(ctx)
	notes := map[string]Record{}
	for _, r := range rows {
		if str(r, "client_id") != cid {
			continue
		}
		priced, e := prices.manual(r)
		if e != nil {
			return 0, e
		}
		key := str(priced, "price_invoice_key")
		if key != "" {
			h, e := prices.invoiceHeader(key)
			if e != nil {
				return 0, e
			}
			notes[key] = h
		}
	}
	ordered := []Record{}
	for _, h := range notes {
		ordered = append(ordered, h)
	}
	sort.Slice(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		if (str(a, "order_id") != "") != (str(b, "order_id") != "") {
			return str(a, "order_id") != ""
		}
		return str(a, "created_at")+str(a, "key") > str(b, "created_at")+str(b, "key")
	})
	if len(ordered) > 0 {
		return installmentCount(ordered[0]["installments"]), nil
	}
	return 3, nil
}

func (s Service) UpdateInvoiceInstallments(ctx context.Context, key string, in Record, user string) (Record, error) {
	n, err := positiveInteger(in["installments"], 360)
	if err != nil {
		return nil, err
	}
	h, err := s.prices(ctx).invoiceHeader(key)
	if err != nil {
		return nil, err
	}
	old := revision(h)
	h["installments"], h["revision"], h["updated_at"], h["updated_by"] = n, old+1, now(), user
	if err = s.DB.Atomic(ctx, []Change{{Table: s.Invoices, Item: h, Revision: old}}); err != nil {
		return nil, err
	}
	return public(h), nil
}

func (s Service) receiptSettingChange(ctx context.Context, oid, cid string, n int64, user string) (Change, error) {
	r, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "CLIENT#"+cid)
	if err != nil {
		return Change{}, err
	}
	create := r == nil
	old := revision(r)
	if create {
		r = record("ORDER#"+oid, "CLIENT#"+cid, "receipt_settings")
	}
	merge(r, Record{"order_id": oid, "client_id": cid, "installments": n, "revision": old + 1, "updated_at": now(), "updated_by": user})
	return Change{Table: s.Orders, Item: r, Create: create, Revision: old}, nil
}

func (s Service) SaveReceiptSettings(ctx context.Context, oid, cid string, in Record, user string) (Record, error) {
	if _, err := s.clientOrderRows(ctx, oid, cid); err != nil {
		return nil, err
	}
	r, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "CLIENT#"+cid)
	if err != nil {
		return nil, err
	}
	if err = checkExpectedRevision(r, in); err != nil {
		return nil, err
	}
	old, create := revision(r), r == nil
	if create {
		r = record("ORDER#"+oid, "CLIENT#"+cid, "receipt_settings")
	}
	_, hasCount := in["installments"]
	_, hasStart := in["installment_start_date"]
	_, hasFixed := in["fixed_due_day"]
	inherit, hasInherit := in["inherit_dates"]
	if hasInherit && inherit != true {
		return nil, fmt.Errorf("opção de herança inválida")
	}
	if hasInherit && (hasStart || hasFixed) {
		return nil, fmt.Errorf("escolha herdar ou definir datas")
	}
	if !hasCount && !hasStart && !hasFixed && !hasInherit {
		return nil, fmt.Errorf("informe o parcelamento ou as datas")
	}
	if hasCount {
		n, err := positiveInteger(in["installments"], 360)
		if err != nil {
			return nil, err
		}
		r["installments"] = n
	}
	if hasInherit {
		delete(r, "merge_preserve_dates")
		delete(r, "installment_start_date")
		delete(r, "fixed_due_day")
	} else if _, err = datePatch(r, in); err != nil {
		return nil, err
	}
	if hasStart || hasFixed {
		delete(r, "merge_preserve_dates")
	}
	merge(r, Record{"order_id": oid, "client_id": cid, "revision": old + 1, "updated_at": now(), "updated_by": user})
	changes := []Change{{Table: s.Orders, Item: r, Create: create, Revision: old}}
	if hasStart || hasFixed || hasInherit {
		changes = append(changes, s.logChange("client_order_installment_dates_updated", oid, user, Record{"order_id": oid, "client_id": cid, "inherit_dates": hasInherit}))
	}
	if err = s.DB.Atomic(ctx, changes); err != nil {
		return nil, err
	}
	return public(r), nil
}

func (s Service) UpdatePrintingInstallments(ctx context.Context, id string, in Record, user string) (Record, error) {
	n, err := positiveInteger(in["installments"], 360)
	if err != nil {
		return nil, err
	}
	v, err := s.DB.Get(ctx, s.Logs, "VERIFY#"+id, "META")
	if err != nil {
		return nil, err
	}
	if v == nil || str(v, "created_by") != user || str(v, "status") != "ready" {
		return nil, fmt.Errorf("verificação não disponível")
	}
	h, err := s.DB.Get(ctx, s.Logs, "SNAPSHOT#"+str(v, "snapshot_id"), "META")
	if err != nil {
		return nil, err
	}
	if h == nil {
		return nil, fmt.Errorf("documento não encontrado")
	}
	change, err := s.receiptSettingChange(ctx, str(v, "order_id"), str(v, "client_id"), n, user)
	if err != nil {
		return nil, err
	}
	old := revision(h)
	h["revision"], h["installments"] = old+1, n
	if err = s.DB.Atomic(ctx, []Change{change, {Table: s.Logs, Item: h, Revision: old}, s.logChange("installments_updated", id, user, Record{"installments": n})}); err != nil {
		return nil, err
	}
	return s.verificationResponse(ctx, v)
}

func receiptRows(rows []Record, cid, mode string, limit int64) []Record {
	out := []Record{}
	for _, r := range rows {
		if str(r, "client_id") == cid && (mode == "all" || r["bipado"] == true) {
			out = append(out, r)
		}
	}
	if mode == "latest" {
		sort.Slice(out, func(i, j int) bool {
			a, b := checkedTime(out[i]), checkedTime(out[j])
			if !a.Equal(b) {
				return a.After(b)
			}
			return str(out[i], "id") > str(out[j], "id")
		})
		if limit > 0 && limit < int64(len(out)) {
			out = out[:limit]
		}
	}
	return out
}

func checkedTime(r Record) time.Time {
	for _, field := range []string{"bipado_received_at", "bipado_at"} {
		if value, err := time.Parse(time.RFC3339Nano, str(r, field)); err == nil {
			return value
		}
	}
	return time.Time{}
}

func (s Service) CreateReceipt(ctx context.Context, baseID string, in Record, user string) (Record, error) {
	mode, request := str(in, "mode"), str(in, "request_id")
	if mode != "all" && mode != "checked" && mode != "latest" {
		return nil, fmt.Errorf("modo de relatório inválido")
	}
	if request == "" || len(request) > 80 {
		return nil, fmt.Errorf("request_id obrigatório")
	}
	var limit int64
	var err error
	if value, ok := in["limit"]; ok && value != nil {
		limit, err = positiveInteger(value, 1000000000)
		if err != nil {
			return nil, err
		}
	}
	base, err := s.DB.Get(ctx, s.Logs, "VERIFY#"+baseID, "META")
	if err != nil {
		return nil, err
	}
	if base == nil || str(base, "created_by") != user || str(base, "status") != "ready" {
		return nil, fmt.Errorf("selecione o cliente e o pedido antes de imprimir")
	}
	orderCondition, err := s.printOrderCondition(ctx, base)
	if err != nil {
		return nil, err
	}
	id := digest([]byte(user + "#receipt#" + request))[:32]
	fingerprint := digest([]byte(fmt.Sprint(baseID, "#", mode, "#", limit)))
	v, err := s.DB.Get(ctx, s.Logs, "VERIFY#"+id, "META")
	if err != nil {
		return nil, err
	}
	choice := Record{"client_id": str(base, "client_id"), "order_id": str(base, "order_id"), "matched_item_ids": base["matched_item_ids"]}
	if v != nil {
		if str(v, "fingerprint") != fingerprint {
			return nil, ErrConflict
		}
	} else {
		v = logRecord("VERIFY#"+id, "META", "verification", user)
		merge(v, Record{"id": id, "verification_id": uuid(), "fingerprint": fingerprint, "ean": str(base, "ean"), "kind": "order", "receipt_mode": mode, "receipt_limit": limit, "status": "needs_selection", "candidates": []Record{choice}, "g1pk": "VERIFICATIONS", "g1sk": now() + "#" + id})
		if err = s.DB.Atomic(ctx, []Change{{Table: s.Logs, Item: v, Create: true}, orderCondition}); err != nil {
			return nil, err
		}
	}
	return s.SelectPrinting(ctx, id, choice, user)
}
