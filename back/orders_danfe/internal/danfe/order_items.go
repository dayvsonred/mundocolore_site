package danfe

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type ItemEditRequest struct {
	Code             string `json:"code"`
	Color            string `json:"color"`
	Size             string `json:"size"`
	Reason           string `json:"reason"`
	ExpectedRevision *int64 `json:"expected_revision"`
	DryRun           bool   `json:"dry_run"`
	PreviewToken     string `json:"preview_token"`
}

func itemEditBlocked(r Record) string {
	if str(r, "reservation_id") != "" {
		return "Item com impressão reservada ou pendente de resolução. Resolva a impressão antes de editar."
	}
	if r["bipado"] == true {
		return "Desfaça a conferência desta unidade antes de editar."
	}
	return ""
}

func (s Service) EditOrderItem(ctx context.Context, oid, id string, in ItemEditRequest, user string) (Record, error) {
	if user == "" {
		return nil, fmt.Errorf("faça login novamente")
	}
	if in.ExpectedRevision == nil || *in.ExpectedRevision < 0 {
		return nil, fmt.Errorf("versão do item obrigatória; atualize o pedido")
	}
	for label, value := range map[string]string{"roupa": in.Code, "cor": in.Color, "tamanho": in.Size, "motivo": in.Reason} {
		if strings.TrimSpace(value) == "" || utf8.RuneCountInString(value) > 200 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
			return nil, fmt.Errorf("%s deve conter entre 1 e 200 caracteres, sem caracteres de controle", label)
		}
		if label != "motivo" && strings.Contains(value, "#") {
			return nil, fmt.Errorf("%s não pode conter #", label)
		}
	}
	sk, err := itemSK(id)
	if err != nil {
		return nil, err
	}
	o, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
	if err != nil {
		return nil, err
	}
	r, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, sk)
	if err != nil {
		return nil, err
	}
	if o == nil || r == nil || str(r, "order_id") != oid || str(r, "id") != id {
		return nil, fmt.Errorf("item não encontrado neste pedido")
	}
	committed, err := s.committed(ctx, []Record{r})
	if err != nil {
		return nil, err
	}
	if len(committed) != 1 {
		return nil, fmt.Errorf("aguarde a conclusão da importação antes de editar")
	}
	if revision(r) != *in.ExpectedRevision {
		return nil, fmt.Errorf("O item foi alterado. Atualize o pedido e confira os dados novamente: %w", ErrConflict)
	}
	if message := itemEditBlocked(r); message != "" {
		return nil, fmt.Errorf("%s: %w", message, ErrConflict)
	}
	updated := merge(Record{}, r)
	updated["code"], updated["color"], updated["size"] = normalized(in.Code), normalized(in.Color), normalizedSize(in.Size)
	if str(updated, "code") == str(r, "code") && str(updated, "color") == str(r, "color") && str(updated, "size") == str(r, "size") {
		return nil, fmt.Errorf("altere roupa, cor ou tamanho antes de conferir")
	}
	updated["g3pk"] = "VARIANT#" + str(r, "collection_key") + "#" + variant(str(updated, "code"), str(updated, "size"), str(updated, "color"))
	prices := s.prices(ctx)
	before, err := prices.manual(r)
	if err != nil {
		return nil, err
	}
	after, err := prices.manual(updated)
	if err != nil {
		return nil, err
	}
	// Bind the confirmation to the exact item, revision, proposed values and
	// effective invoice/pricing data. A spread change requires a fresh preview.
	b, err := json.Marshal(Record{"before": before, "after": after, "reason": strings.TrimSpace(in.Reason), "revision": revision(r)})
	if err != nil {
		return nil, err
	}
	token := digest(b)
	if in.DryRun {
		return Record{"before": before, "item": after, "preview_token": token}, nil
	}
	if in.PreviewToken == "" || in.PreviewToken != token {
		return nil, fmt.Errorf("Os dados ou preços mudaram. Confira a alteração novamente antes de confirmar: %w", ErrConflict)
	}
	old := revision(r)
	updated["revision"], updated["updated_at"], updated["updated_by"] = old+1, now(), user
	// Persist only the current derived prices, keeping the original CSV value
	// available as the fallback when no XML matches the corrected variant.
	for _, field := range []string{"cost_price_cents", "sale_price_cents", "spread_percent", "price_source"} {
		updated[field] = after[field]
	}
	delete(updated, "price_invoice_key")
	if key := str(after, "price_invoice_key"); key != "" {
		updated["price_invoice_key"] = key
	}
	orderRevision := revision(o)
	o["revision"] = orderRevision + 1
	o["items_revision"] = cents(o, "items_revision") + 1
	o["items_updated_at"] = now()
	changes := []Change{
		{Table: s.Orders, Item: updated, Revision: old},
		{Table: s.Orders, Item: o, Revision: orderRevision},
		s.logChange("manual_item_updated", id, user, Record{"order_id": oid, "item_id": id, "client_id": str(r, "client_id"), "reason": strings.TrimSpace(in.Reason), "before": before, "after": after}),
	}
	if err = s.DB.Atomic(ctx, changes); err != nil {
		return nil, err
	}
	merge(after, Record{"revision": old + 1, "updated_at": updated["updated_at"], "updated_by": user})
	return Record{"item": after}, nil
}

// Keep printing snapshots immutable, but refuse to prepare a new print after
// an item correction. The order condition is checked in the print transaction.
func (s Service) printOrderCondition(ctx context.Context, v Record) (Change, error) {
	h, err := s.DB.Get(ctx, s.Logs, "SNAPSHOT#"+str(v, "snapshot_id"), "META")
	if err != nil {
		return Change{}, err
	}
	o, err := s.DB.Get(ctx, s.Orders, "ORDER#"+str(v, "order_id"), "META")
	if err != nil {
		return Change{}, err
	}
	if err = operationAvailable(o); err != nil {
		return Change{}, err
	}
	if h == nil || o == nil || cents(h, "order_items_revision") != cents(o, "items_revision") {
		return Change{}, fmt.Errorf("Itens do pedido foram editados. Faça uma nova busca antes de imprimir.")
	}
	if str(v, "kind") == "order" && cents(h, "order_pricing_revision") != cents(o, "pricing_revision") {
		return Change{}, fmt.Errorf("Valores do pedido foram alterados. Faça uma nova busca antes de imprimir.")
	}
	if str(v, "kind") == "order" {
		dates, err := s.receiptDates(ctx, str(v, "order_id"), str(v, "client_id"))
		if err != nil {
			return Change{}, err
		}
		expected := str(h, "schedule_fingerprint")
		if (expected != "" && expected != scheduleFingerprint(dates)) || (expected == "" && str(dates, "installment_start_date") != "") {
			return Change{}, fmt.Errorf("Datas do parcelamento foram alteradas. Atualize os valores do pedido ou faça uma nova busca antes de imprimir.")
		}
	}
	return Change{Table: s.Orders, Item: o, Revision: revision(o)}, nil
}

func lookupPredatesEdit(o, v Record) bool {
	updated, err := time.Parse(time.RFC3339Nano, str(o, "items_updated_at"))
	if err != nil {
		return false
	}
	created, err := time.Parse(time.RFC3339Nano, str(v, "created_at"))
	return err != nil || updated.After(created)
}

var searchAccents = strings.NewReplacer("Á", "A", "À", "A", "Â", "A", "Ã", "A", "Ä", "A", "É", "E", "È", "E", "Ê", "E", "Ë", "E", "Í", "I", "Ì", "I", "Î", "I", "Ï", "I", "Ó", "O", "Ò", "O", "Ô", "O", "Õ", "O", "Ö", "O", "Ú", "U", "Ù", "U", "Û", "U", "Ü", "U", "Ç", "C")

func itemSearch(value, query string) bool {
	return strings.Contains(searchAccents.Replace(normalized(value)), searchAccents.Replace(normalized(query)))
}

func validateItemFilters(q map[string]string) error {
	if q["use_csv_price"] != "" && q["use_csv_price"] != "true" && q["use_csv_price"] != "false" {
		return fmt.Errorf("filtro de valor planilha inválido")
	}
	if q["checked"] != "" && q["checked"] != "true" && q["checked"] != "false" {
		return fmt.Errorf("filtro de conferência inválido")
	}
	if q["invoice_status"] != "" && q["invoice_status"] != "linked" && q["invoice_status"] != "pending" {
		return fmt.Errorf("filtro de DANFE inválido")
	}
	for _, prefix := range []string{"cost", "sale"} {
		for _, suffix := range []string{"min", "max"} {
			key := prefix + "_" + suffix + "_cents"
			if q[key] != "" {
				n, err := strconv.ParseInt(q[key], 10, 64)
				if err != nil || n < 0 || n > 10100000000000 {
					return fmt.Errorf("intervalo de preço inválido")
				}
			}
		}
		lo, _ := strconv.ParseInt(q[prefix+"_min_cents"], 10, 64)
		hi, _ := strconv.ParseInt(q[prefix+"_max_cents"], 10, 64)
		if q[prefix+"_max_cents"] != "" && lo > hi {
			return fmt.Errorf("preço mínimo não pode ser maior que o máximo")
		}
	}
	return nil
}

func itemTextMatches(r Record, q map[string]string) bool {
	for field, key := range map[string]string{"client_name": "client", "code": "code", "color": "color"} {
		if !itemSearch(str(r, field), q[key]) {
			return false
		}
	}
	return (q["client_id"] == "" || q["client_id"] == str(r, "client_id")) &&
		(q["order_id"] == "" || q["order_id"] == str(r, "order_id")) &&
		(q["use_csv_price"] == "" || (q["use_csv_price"] == "true") == (r["use_csv_price"] == true)) &&
		(q["size"] == "" || sizeKey(q["size"]) == sizeKey(str(r, "size"))) &&
		(q["checked"] == "" || (q["checked"] == "true") == (r["bipado"] == true))
}

func itemPriceMatches(r Record, q map[string]string) bool {
	for prefix, field := range map[string]string{"cost": "cost_price_cents", "sale": "sale_price_cents"} {
		lo, _ := strconv.ParseInt(q[prefix+"_min_cents"], 10, 64)
		hi, _ := strconv.ParseInt(q[prefix+"_max_cents"], 10, 64)
		if (q[prefix+"_min_cents"] != "" && cents(r, field) < lo) || (q[prefix+"_max_cents"] != "" && cents(r, field) > hi) {
			return false
		}
	}
	notes := records(r["invoices"])
	if q["invoice_status"] == "linked" && len(notes) == 0 || q["invoice_status"] == "pending" && len(notes) != 0 {
		return false
	}
	if q["invoice_q"] != "" {
		for _, note := range notes {
			if itemSearch(str(note, "invoice_key")+" "+str(note, "cEAN")+" "+str(note, "cEANTrib")+" "+str(note, "cProd"), q["invoice_q"]) {
				return true
			}
		}
		return false
	}
	return true
}

type orderItemsCursor struct {
	Scope    string `json:"scope"`
	Position string `json:"position"`
}

func (s Service) OrderDetail(ctx context.Context, oid string, q map[string]string, limit int) (Record, error) {
	if err := validateItemFilters(q); err != nil {
		return nil, err
	}
	o, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
	if err != nil {
		return nil, err
	}
	if o == nil {
		return nil, fmt.Errorf("pedido não encontrado")
	}
	filters := Record{"order_id": oid}
	for _, k := range []string{"client", "client_id", "code", "color", "size", "checked", "use_csv_price", "invoice_status", "invoice_q", "cost_min_cents", "cost_max_cents", "sale_min_cents", "sale_max_cents"} {
		filters[k] = q[k]
	}
	b, _ := json.Marshal(filters)
	scope := digest(b)
	cursor := ""
	if q["cursor"] != "" {
		var c orderItemsCursor
		b, err := base64.RawURLEncoding.DecodeString(q["cursor"])
		if err != nil || json.Unmarshal(b, &c) != nil || c.Scope != scope || c.Position == "" {
			return nil, fmt.Errorf("paginação inválida para estes filtros; atualize a busca")
		}
		cursor = c.Position
	}
	items := []Record{}
	prices := s.prices(ctx)
	// Fill a result page across storage pages. Bound each request so a sparse
	// search remains resumable without an unbounded Lambda invocation.
	for pages := 0; pages < 20 && len(items) < limit; pages++ {
		rows, next, err := s.DB.Page(ctx, s.Orders, "", "ORDER#"+oid, "ITEM#", limit-len(items), cursor)
		if err != nil {
			return nil, err
		}
		rows, err = s.committed(ctx, rows)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if !itemTextMatches(r, q) {
				continue
			}
			v, err := prices.manual(r)
			if err != nil {
				return nil, err
			}
			if itemPriceMatches(v, q) {
				v["edit_blocked_reason"] = itemEditBlocked(r)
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
	imports, err := all(ctx, s.DB, s.Orders, "", "ORDER#"+oid, "IMPORT#")
	if err != nil {
		return nil, err
	}
	history := []Record{}
	for _, r := range imports {
		history = append(history, public(r))
	}
	return Record{"record": public(o), "items": items, "next_cursor": next, "imports": history}, nil
}

func (s Service) OrderItemOptions(ctx context.Context, oid string) (Record, error) {
	o, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
	if err != nil {
		return nil, err
	}
	if o == nil {
		return nil, fmt.Errorf("pedido não encontrado")
	}
	rows, err := all(ctx, s.DB, s.Orders, "", "ORDER#"+oid, "ITEM#")
	if err != nil {
		return nil, err
	}
	rows, err = s.committed(ctx, rows)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	sizes := []string{}
	for _, r := range rows {
		size := normalizedSize(str(r, "size"))
		if !seen[size] {
			seen[size] = true
			sizes = append(sizes, size)
		}
	}
	sort.Strings(sizes)
	return Record{"sizes": sizes}, nil
}
