package danfe

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

func validateInstallmentDate(start string, fixed bool) error {
	if start == "" {
		if fixed {
			return fmt.Errorf("informe a data início parcelamento para usar vencimento dia fixo")
		}
		return nil
	}
	d, err := time.Parse("2006-01-02", start)
	if err != nil || len(start) != 10 || d.Year() < 1 {
		return fmt.Errorf("data início parcelamento inválida; use AAAA-MM-DD")
	}
	return nil
}

func datePatch(r, in Record) (bool, error) {
	_, hasStart := in["installment_start_date"]
	_, hasFixed := in["fixed_due_day"]
	if !hasStart && !hasFixed {
		return false, nil
	}
	start, fixed := str(r, "installment_start_date"), r["fixed_due_day"] == true
	if hasStart {
		v, ok := in["installment_start_date"].(string)
		if !ok {
			return false, fmt.Errorf("data início parcelamento deve ser uma data ou vazia")
		}
		start = strings.TrimSpace(v)
		if start == "" {
			fixed = false
		}
	}
	if hasFixed {
		v, ok := in["fixed_due_day"].(bool)
		if !ok {
			return false, fmt.Errorf("vencimento dia fixo deve ser verdadeiro ou falso")
		}
		fixed = v
	}
	if err := validateInstallmentDate(start, fixed); err != nil {
		return false, err
	}
	changed := start != str(r, "installment_start_date") || fixed != (r["fixed_due_day"] == true)
	r["installment_start_date"], r["fixed_due_day"] = start, fixed
	return changed, nil
}

func (s Service) receiptDates(ctx context.Context, oid, cid string) (Record, error) {
	for _, source := range []struct{ table, pk, sk, name string }{
		{s.Orders, "ORDER#" + oid, "CLIENT#" + cid, "client_order"},
		{s.Customers, "CLIENT#" + cid, "META", "customer"},
		{s.Orders, "ORDER#" + oid, "META", "order"},
	} {
		r, err := s.DB.Get(ctx, source.table, source.pk, source.sk)
		if err != nil {
			return nil, err
		}
		start := str(r, "installment_start_date")
		if source.name == "client_order" && r["merge_preserve_dates"] == true && start == "" {
			return Record{"installment_start_date": "", "fixed_due_day": false, "schedule_source": "client_order"}, nil
		}
		if start == "" {
			continue
		}
		fixed := r["fixed_due_day"] == true
		if err := validateInstallmentDate(start, fixed); err != nil {
			return nil, err
		}
		return Record{"installment_start_date": start, "fixed_due_day": fixed, "schedule_source": source.name}, nil
	}
	return Record{"installment_start_date": "", "fixed_due_day": false, "schedule_source": "none"}, nil
}

func scheduleFingerprint(dates Record) string {
	b, _ := json.Marshal(Record{"start": str(dates, "installment_start_date"), "fixed": dates["fixed_due_day"] == true})
	return digest(b)
}

func installmentSchedule(total, count int64, dates Record) ([]Record, error) {
	start, fixed := str(dates, "installment_start_date"), dates["fixed_due_day"] == true
	if count < 1 || count > 360 || total < 0 {
		return nil, fmt.Errorf("parcelamento inválido")
	}
	if err := validateInstallmentDate(start, fixed); err != nil {
		return nil, err
	}
	d, _ := time.Parse("2006-01-02", start)
	out := []Record{}
	for index := int64(0); index < count; index++ {
		amount := total / count
		if index < total%count {
			amount++
		}
		row := Record{"number": index + 1, "amount_cents": amount, "due_date": ""}
		if start != "" {
			due := d.AddDate(0, 0, int(index)*30)
			if fixed {
				month := time.Date(d.Year(), d.Month()+time.Month(index), 1, 0, 0, 0, 0, time.UTC)
				last := month.AddDate(0, 1, -1).Day()
				day := d.Day()
				if day > last {
					day = last
				}
				due = time.Date(month.Year(), month.Month(), day, 0, 0, 0, 0, time.UTC)
			}
			if due.Year() > 9999 {
				return nil, fmt.Errorf("vencimento fora do intervalo de datas permitido")
			}
			row["due_date"] = due.Format("2006-01-02")
		}
		out = append(out, row)
	}
	return out, nil
}

func addInstallmentSchedule(doc, dates Record) error {
	rows, err := installmentSchedule(cents(doc, "total_sale_price_cents"), installmentCount(doc["installments"]), dates)
	if err != nil {
		return err
	}
	merge(doc, Record{"installment_start_date": str(dates, "installment_start_date"), "fixed_due_day": dates["fixed_due_day"] == true, "installment_schedule": rows})
	if str(dates, "schedule_source") != "" {
		doc["schedule_source"] = dates["schedule_source"]
	}
	return nil
}

func checkExpectedRevision(r, in Record) error {
	value, exists := in["expected_revision"]
	if !exists {
		return nil
	}
	switch v := value.(type) {
	case float64:
		if v < 0 || v != float64(int64(v)) {
			return fmt.Errorf("versão inválida")
		}
	case int, int64:
	default:
		return fmt.Errorf("versão inválida")
	}
	n := cents(Record{"v": value}, "v")
	if n < 0 {
		return fmt.Errorf("versão inválida")
	}
	if n != revision(r) {
		return fmt.Errorf("configuração alterada; atualize a consulta: %w", ErrConflict)
	}
	return nil
}

type OrderDatesRequest struct {
	StartDate        string `json:"installment_start_date"`
	Fixed            bool   `json:"fixed_due_day"`
	ExpectedRevision *int64 `json:"expected_revision"`
}
type OrderDatesClient struct {
	ID               string `json:"id"`
	ExpectedRevision *int64 `json:"expected_revision"`
}
type ApplyOrderDatesRequest struct {
	ScheduleRevision *int64             `json:"schedule_revision"`
	Clients          []OrderDatesClient `json:"clients"`
}

func (s Service) OrderDates(ctx context.Context, oid string) (Record, error) {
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
	byID := map[string]Record{}
	for _, r := range rows {
		cid := str(r, "client_id")
		byID[cid] = Record{"id": cid, "name": str(r, "client_name")}
	}
	keys := []Record{}
	for cid := range byID {
		keys = append(keys, Record{"pk": "ORDER#" + oid, "sk": "CLIENT#" + cid})
	}
	settings, err := s.DB.BatchGet(ctx, s.Orders, keys)
	if err != nil {
		return nil, err
	}
	for _, r := range settings {
		if c := byID[str(r, "client_id")]; c != nil {
			c["revision"] = revision(r)
		}
	}
	clients := []Record{}
	for _, c := range byID {
		if c["revision"] == nil {
			c["revision"] = int64(0)
		}
		clients = append(clients, c)
	}
	sort.Slice(clients, func(i, j int) bool { return str(clients[i], "id") < str(clients[j], "id") })
	return Record{"order": public(o), "clients": clients, "client_count": len(clients)}, nil
}

func (s Service) SaveOrderDates(ctx context.Context, oid string, in OrderDatesRequest, user string) (Record, error) {
	if user == "" || in.ExpectedRevision == nil {
		return nil, fmt.Errorf("usuário e versão do pedido obrigatórios")
	}
	if err := validateInstallmentDate(in.StartDate, in.Fixed); err != nil {
		return nil, err
	}
	o, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
	if err != nil {
		return nil, err
	}
	if o == nil {
		return nil, fmt.Errorf("pedido não encontrado")
	}
	old := revision(o)
	if old != *in.ExpectedRevision {
		return nil, ErrConflict
	}
	o["installment_start_date"], o["fixed_due_day"] = in.StartDate, in.Fixed
	o["revision"], o["schedule_revision"] = old+1, cents(o, "schedule_revision")+1
	o["updated_at"], o["updated_by"] = now(), user
	if err = s.DB.Atomic(ctx, []Change{{Table: s.Orders, Item: o, Revision: old}, s.logChange("order_installment_dates_updated", oid, user, Record{"order_id": oid, "installment_start_date": in.StartDate, "fixed_due_day": in.Fixed})}); err != nil {
		return nil, err
	}
	return public(o), nil
}

// Batches keep the header condition, customer/order changes and audit inside a
// single DynamoDB transaction. They never pin an inherited installment count.
func (s Service) ApplyOrderDates(ctx context.Context, oid string, in ApplyOrderDatesRequest, user string) (Record, error) {
	if user == "" || in.ScheduleRevision == nil || len(in.Clients) < 1 || len(in.Clients) > 90 {
		return nil, fmt.Errorf("informe versão e entre 1 e 90 clientes por lote")
	}
	o, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
	if err != nil {
		return nil, err
	}
	if o == nil || cents(o, "schedule_revision") != *in.ScheduleRevision {
		return nil, ErrConflict
	}
	if str(o, "installment_start_date") == "" {
		return nil, fmt.Errorf("defina a data do grupo antes de aplicar aos clientes")
	}
	info, err := s.OrderDates(ctx, oid)
	if err != nil {
		return nil, err
	}
	allowed := map[string]bool{}
	for _, c := range records(info["clients"]) {
		allowed[str(c, "id")] = true
	}
	changes := []Change{}
	seen := map[string]bool{}
	for _, c := range in.Clients {
		if c.ExpectedRevision == nil || seen[c.ID] || !allowed[c.ID] {
			return nil, fmt.Errorf("cliente inválido, repetido ou sem versão")
		}
		seen[c.ID] = true
		r, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "CLIENT#"+c.ID)
		if err != nil {
			return nil, err
		}
		old, create := revision(r), r == nil
		if old != *c.ExpectedRevision {
			return nil, ErrConflict
		}
		if create {
			r = record("ORDER#"+oid, "CLIENT#"+c.ID, "receipt_settings")
		}
		merge(r, Record{"order_id": oid, "client_id": c.ID, "revision": old + 1, "updated_at": now(), "updated_by": user})
		r["installment_start_date"], r["fixed_due_day"] = o["installment_start_date"], o["fixed_due_day"]
		changes = append(changes, Change{Table: s.Orders, Item: r, Create: create, Revision: old})
	}
	changes = append(changes, Change{Table: s.Orders, Item: o, Revision: revision(o)}, s.logChange("order_installment_dates_applied", oid, user, Record{"order_id": oid, "client_count": len(in.Clients)}))
	if err = s.DB.Atomic(ctx, changes); err != nil {
		return nil, err
	}
	return Record{"updated_count": len(in.Clients)}, nil
}
