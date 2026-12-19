package danfe

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
)

// Conference snapshots and live order price overrides are committed together.
// Scans, fiscal fields and historical receipt snapshots remain untouched.
type ConferenceRowInput struct {
	ID                   string `json:"id"`
	Source               string `json:"source"`
	Cost                 *int64 `json:"cost_price_cents"`
	Sale                 *int64 `json:"sale_price_cents"`
	ManualCost           bool   `json:"manual_cost"`
	ManualSale           bool   `json:"manual_sale"`
	Note                 string `json:"note"`
	ExpectedItemRevision *int64 `json:"expected_item_revision"`
}

type ConferenceSaveRequest struct {
	ExpectedRevision *int64               `json:"expected_revision"`
	RequestID        string               `json:"request_id"`
	Reason           string               `json:"reason"`
	Rows             []ConferenceRowInput `json:"rows"`
}

type conferenceCursor struct {
	OrderID       string `json:"order_id"`
	Revision      int64  `json:"revision"`
	OrderRevision int64  `json:"order_revision"`
	Position      string `json:"position"`
}

var conferenceRequestPattern = regexp.MustCompile(`^[a-zA-Z0-9-]{8,80}$`)

func conferenceRowKey(id, source string) (string, error) {
	if source == "order" {
		if _, err := itemSK(id); err != nil {
			return "", err
		}
		return "ROW#" + id, nil
	}
	return "", fmt.Errorf("origem ou identificador da linha inválido")
}

func (s Service) Conference(ctx context.Context, oid string, q map[string]string, limit int) (Record, error) {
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
	pk := "CONFERENCE#" + oid
	meta, err := s.DB.Get(ctx, s.Orders, pk, "META")
	if err != nil {
		return nil, err
	}
	cursor := conferenceCursor{OrderID: oid, Revision: revision(meta), OrderRevision: revision(o)}
	if q["cursor"] != "" {
		b, e := base64.RawURLEncoding.DecodeString(q["cursor"])
		if e != nil || json.Unmarshal(b, &cursor) != nil || cursor.OrderID != oid || cursor.Position == "" {
			return nil, fmt.Errorf("paginação inválida para esta conferência")
		}
		if cursor.Revision != revision(meta) || cursor.OrderRevision != revision(o) {
			return nil, fmt.Errorf("conferência alterada durante a consulta; recarregue os dados: %w", ErrConflict)
		}
	}
	items := []Record{}
	next := ""
	{
		rows, position, e := s.DB.Page(ctx, s.Orders, "", "ORDER#"+oid, "ITEM#", limit, cursor.Position)
		if e != nil {
			return nil, e
		}
		rows, e = s.committed(ctx, rows)
		if e != nil {
			return nil, e
		}
		keys := []Record{}
		for _, row := range rows {
			keys = append(keys, Record{"pk": pk, "sk": "ROW#" + str(row, "id")})
		}
		savedRows, e := s.DB.BatchGet(ctx, s.Orders, keys)
		if e != nil {
			return nil, e
		}
		byID := map[string]Record{}
		for _, row := range savedRows {
			byID[str(row, "id")] = row
		}
		prices := s.prices(ctx)
		for _, row := range rows {
			v, e := prices.manual(row)
			if e != nil {
				return nil, e
			}
			v["source"], v["order_name"] = "order", str(o, "name")
			v["snapshot_saved"] = false
			if saved := byID[str(row, "id")]; saved != nil {
				for _, field := range []string{"note", "saved_at", "saved_by"} {
					v[field] = saved[field]
				}
				v["snapshot_saved"] = cents(saved, "cost_price_cents") == cents(v, "cost_price_cents") && cents(saved, "sale_price_cents") == cents(v, "sale_price_cents") && saved["manual_cost"] == v["manual_cost"] && saved["manual_sale"] == v["manual_sale"]
			}
			// Identity and scan state always come from the live original unit.
			items = append(items, v)
		}
		cursor.Position = position
		if position != "" {
			next = "continue"
		}
	}
	// Reject a page read concurrently with a save, including the final page.
	current, err := s.DB.Get(ctx, s.Orders, pk, "META")
	if err != nil {
		return nil, err
	}
	if revision(current) != cursor.Revision {
		return nil, fmt.Errorf("conferência alterada durante a consulta; recarregue os dados: %w", ErrConflict)
	}
	currentOrder, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
	if err != nil {
		return nil, err
	}
	if revision(currentOrder) != cursor.OrderRevision {
		return nil, fmt.Errorf("pedido alterado durante a consulta; recarregue os dados: %w", ErrConflict)
	}
	if next != "" {
		b, _ := json.Marshal(cursor)
		next = base64.RawURLEncoding.EncodeToString(b)
	}
	return Record{"items": items, "next_cursor": next, "revision": cursor.Revision, "saved_at": str(meta, "saved_at"), "saved_by": str(meta, "saved_by")}, nil
}

func (s Service) SaveConference(ctx context.Context, oid string, in ConferenceSaveRequest, user string) (Record, error) {
	if user == "" || in.ExpectedRevision == nil || *in.ExpectedRevision < 0 || !conferenceRequestPattern.MatchString(in.RequestID) || len(in.Rows) < 1 || len(in.Rows) > 40 {
		return nil, fmt.Errorf("usuário, versão, identificador e lote de 1 a 40 linhas obrigatórios")
	}
	reason, err := cleanManualText(in.Reason, "motivo", 500, true)
	if err != nil {
		return nil, err
	}
	pk := "CONFERENCE#" + oid
	requestKey := "REQUEST#" + user + "#" + in.RequestID
	body, _ := json.Marshal(in)
	fingerprint := digest(body)
	previous, err := s.DB.Get(ctx, s.Orders, pk, requestKey)
	if err != nil {
		return nil, err
	}
	if previous != nil {
		if str(previous, "fingerprint") != fingerprint {
			return nil, fmt.Errorf("identificador já utilizado com outros valores: %w", ErrConflict)
		}
		return Record{"revision": revision(previous), "saved_at": previous["saved_at"], "saved_count": len(in.Rows), "item_revisions": previous["item_revisions"]}, nil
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
	meta, err := s.DB.Get(ctx, s.Orders, pk, "META")
	if err != nil {
		return nil, err
	}
	if revision(meta) != *in.ExpectedRevision {
		return nil, fmt.Errorf("outra pessoa alterou a conferência; recarregue antes de salvar: %w", ErrConflict)
	}
	stamp := now()
	changes, audit := []Change{}, []Record{}
	seen := map[string]bool{}
	pricesChanged := false
	prices := s.prices(ctx)
	itemRevisions := map[string]int64{}
	for _, input := range in.Rows {
		sk, e := conferenceRowKey(input.ID, input.Source)
		if e != nil || seen[input.ID] {
			return nil, fmt.Errorf("linha inválida ou repetida")
		}
		seen[input.ID] = true
		if input.Cost == nil || input.Sale == nil || *input.Cost < 0 || *input.Sale < 0 || *input.Cost > 100000000000 || *input.Sale > 10100000000000 {
			return nil, fmt.Errorf("informe custo e venda válidos em centavos, sem valores negativos")
		}
		note, e := cleanManualText(input.Note, "observação", 500, false)
		if e != nil {
			return nil, e
		}
		old, e := s.DB.Get(ctx, s.Orders, pk, sk)
		if e != nil {
			return nil, e
		}
		row := record(pk, sk, "manual_conference_row")
		merge(row, Record{"id": input.ID, "order_id": oid, "source": input.Source, "cost_price_cents": *input.Cost, "sale_price_cents": *input.Sale,
			"manual_cost": input.ManualCost, "manual_sale": input.ManualSale, "note": note, "saved_at": stamp, "saved_by": user, "revision": revision(old) + 1})
		auditBefore := conferenceAudit(old)
		if old != nil {
			row["created_at"] = old["created_at"]
		}
		if input.Source == "order" {
			if input.ExpectedItemRevision == nil || *input.ExpectedItemRevision < 0 {
				return nil, fmt.Errorf("versão do item obrigatória")
			}
			itemKey, _ := itemSK(input.ID)
			original, e := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, itemKey)
			if e != nil {
				return nil, e
			}
			if original == nil || str(original, "order_id") != oid || str(original, "id") != input.ID {
				return nil, fmt.Errorf("item não pertence ao pedido")
			}
			committed, e := s.committed(ctx, []Record{original})
			if e != nil {
				return nil, e
			}
			if len(committed) != 1 {
				return nil, fmt.Errorf("aguarde a conclusão da importação")
			}
			if revision(original) != *input.ExpectedItemRevision {
				return nil, fmt.Errorf("item alterado; recarregue os dados antes de salvar: %w", ErrConflict)
			}
			updatedItem := merge(Record{}, original)
			delete(updatedItem, "conference_cost_override_cents")
			delete(updatedItem, "conference_sale_override_cents")
			if input.ManualCost {
				updatedItem["conference_cost_override_cents"] = *input.Cost
			}
			if input.ManualSale {
				updatedItem["conference_sale_override_cents"] = *input.Sale
			}
			priced, e := prices.manual(updatedItem)
			if e != nil {
				return nil, e
			}
			if cents(priced, "cost_price_cents") != *input.Cost || cents(priced, "sale_price_cents") != *input.Sale {
				return nil, fmt.Errorf("preços automáticos alterados; recarregue e confira novamente: %w", ErrConflict)
			}
			beforePrice, e := prices.manual(original)
			if e != nil {
				return nil, e
			}
			auditBefore = conferenceAudit(beforePrice)
			auditBefore["note"] = str(old, "note")
			changed := beforePrice["manual_cost"] != input.ManualCost || beforePrice["manual_sale"] != input.ManualSale || cents(beforePrice, "cost_price_cents") != *input.Cost || cents(beforePrice, "sale_price_cents") != *input.Sale
			if changed {
				if str(original, "reservation_id") != "" {
					return nil, fmt.Errorf("resolva a impressão pendente antes de alterar os valores: %w", ErrConflict)
				}
				updatedItem["revision"], updatedItem["updated_at"], updatedItem["updated_by"] = revision(original)+1, stamp, user
				for _, field := range []string{"cost_price_cents", "sale_price_cents", "spread_percent", "price_source", "sale_base_cents", "sale_base_source"} {
					updatedItem[field] = priced[field]
				}
				changes = append(changes, Change{Table: s.Orders, Item: updatedItem, Revision: revision(original)})
				pricesChanged = true
			}
			row["source_revision"] = revision(updatedItem)
			itemRevisions[input.ID] = revision(updatedItem)
			for _, field := range []string{"client_id", "client_name", "code", "color", "size"} {
				row[field] = original[field]
			}
		}
		changes = append(changes, Change{Table: s.Orders, Item: row, Create: old == nil, Revision: revision(old)})
		audit = append(audit, Record{"id": input.ID, "before": auditBefore, "after": conferenceAudit(row)})
	}
	updated := record(pk, "META", "manual_conference")
	merge(updated, Record{"order_id": oid, "revision": revision(meta) + 1, "saved_at": stamp, "saved_by": user})
	if meta != nil {
		updated["created_at"] = meta["created_at"]
	}
	receipt := record(pk, requestKey, "manual_conference_request")
	merge(receipt, Record{"fingerprint": fingerprint, "revision": updated["revision"], "saved_at": stamp, "item_revisions": itemRevisions})
	orderRevision := revision(o)
	o["revision"] = orderRevision + 1
	if pricesChanged {
		o["pricing_revision"], o["pricing_updated_at"] = cents(o, "pricing_revision")+1, stamp
	}
	changes = append(changes, Change{Table: s.Orders, Item: o, Revision: orderRevision}, Change{Table: s.Orders, Item: updated, Create: meta == nil, Revision: revision(meta)},
		Change{Table: s.Orders, Item: receipt, Create: true},
		s.logChange("manual_conference_saved", oid, user, Record{"order_id": oid, "reason": reason, "rows": audit}))
	if err = s.DB.Atomic(ctx, changes); err != nil {
		return nil, err
	}
	return Record{"revision": updated["revision"], "saved_at": stamp, "saved_count": len(in.Rows), "item_revisions": itemRevisions}, nil
}

func conferenceAudit(row Record) Record {
	if row == nil {
		return nil
	}
	out := Record{}
	for _, field := range []string{"source", "client_name", "code", "color", "size", "cost_price_cents", "sale_price_cents", "manual_cost", "manual_sale", "note"} {
		out[field] = row[field]
	}
	return out
}
