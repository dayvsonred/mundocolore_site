package danfe

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/aws/aws-lambda-go/events"
)

type BillingKeyInput struct {
	Label string `json:"label"`
	Kind  string `json:"kind"`
	Value string `json:"value"`
}
type BillingContactInput struct {
	Label            string `json:"label"`
	Phone            string `json:"phone"`
	ExpectedRevision *int64 `json:"expected_revision"`
}
type BillingLineInput struct {
	ClientID    string `json:"client_id"`
	ItemID      string `json:"item_id"`
	Installment int64  `json:"installment"`
	Amount      *int64 `json:"amount_cents"`
	DueDate     string `json:"due_date"`
}
type BillingActionInput struct {
	RequestID        string             `json:"request_id"`
	Source           string             `json:"source"`
	Message          string             `json:"message"`
	Pix              string             `json:"pix"`
	PixKeyID         string             `json:"pix_key_id"`
	Phone            string             `json:"phone"`
	RecipientID      string             `json:"recipient_client_id"`
	ExpectedRevision *int64             `json:"expected_order_revision"`
	Rows             []BillingLineInput `json:"rows"`
}

func billingText(value string, max int) bool {
	return utf8.ValidString(value) && len(value) <= max && strings.IndexFunc(value, unicode.IsControl) < 0
}

// The editable field accepts Brazilian local numbers and explicit international numbers.
func billingPhone(value string) (string, error) {
	value = strings.TrimSpace(value)
	if !regexp.MustCompile(`^\+?[0-9(). \-]+$`).MatchString(value) {
		return "", fmt.Errorf("informe um telefone WhatsApp válido, com DDD e, se internacional, DDI")
	}
	digits := phoneDigits(value)
	international := strings.HasPrefix(value, "+") || strings.HasPrefix(digits, "00")
	if strings.HasPrefix(digits, "00") {
		digits = digits[2:]
	}
	if !international && (len(digits) == 10 || len(digits) == 11) {
		digits = "55" + digits
	}
	if len(digits) < 8 || len(digits) > 15 || strings.HasPrefix(digits, "0") || (!international && len(digits) < 12) {
		return "", fmt.Errorf("informe um telefone WhatsApp válido, com DDD e DDI")
	}
	return digits, nil
}

func (s Service) BillingKeys(ctx context.Context) (Record, error) {
	rows, err := all(ctx, s.DB, s.Orders, "", "BILLING#PIXKEYS", "KEY#")
	if err != nil {
		return nil, err
	}
	out := []Record{}
	for _, row := range rows {
		out = append(out, public(row))
	}
	sort.Slice(out, func(i, j int) bool { return str(out[i], "label") < str(out[j], "label") })
	return Record{"items": out}, nil
}
func (s Service) SaveBillingKey(ctx context.Context, input BillingKeyInput, user string) (Record, error) {
	input.Label, input.Value = strings.TrimSpace(input.Label), strings.TrimSpace(input.Value)
	if user == "" || input.Label == "" || input.Value == "" || !billingText(input.Label, 100) || !billingText(input.Value, 200) || (input.Kind != "pix" && input.Kind != "cnpj") {
		return nil, fmt.Errorf("informe identificação, tipo PIX/CNPJ e uma chave válida")
	}
	normalized := strings.ToLower(input.Value)
	if input.Kind == "cnpj" {
		normalized = strings.NewReplacer(".", "", "/", "", "-", "", " ", "").Replace(normalized)
	}
	id := digest([]byte(input.Kind + "\x00" + normalized))
	r := record("BILLING#PIXKEYS", "KEY#"+id, "billing_pix_key")
	merge(r, Record{"id": id, "label": input.Label, "kind": input.Kind, "value": input.Value, "created_by": user})
	if err := s.DB.Atomic(ctx, []Change{{Table: s.Orders, Item: r, Create: true}}); err != nil {
		if errors.Is(err, ErrConflict) {
			existing, e := s.DB.Get(ctx, s.Orders, str(r, "pk"), str(r, "sk"))
			if e == nil && existing != nil {
				return public(existing), nil
			}
		}
		return nil, err
	}
	return public(r), nil
}

func (s Service) billingCustomer(ctx context.Context, cid string) (Record, error) {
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
	return c, nil
}
func (s Service) BillingContacts(ctx context.Context, cid string) (Record, error) {
	c, err := s.billingCustomer(ctx, cid)
	if err != nil {
		return nil, err
	}
	out := []Record{}
	seen := map[string]bool{}
	if phone, err := billingPhone(str(c, "phone")); err == nil {
		out = append(out, Record{"id": "primary", "label": "Telefone do cadastro", "phone": phone, "client_id": cid})
		seen[phone] = true
	}
	for _, sourceID := range uniqueStrings(append([]string{cid}, stringList(c["billing_contact_sources"])...)) {
		if sourceID != cid {
			source, e := s.DB.Get(ctx, s.Customers, "CLIENT#"+sourceID, "META")
			if e != nil {
				return nil, e
			}
			if phone, e := billingPhone(str(source, "phone")); e == nil && !seen[phone] {
				out = append(out, Record{"id": "source:" + sourceID + ":primary", "label": "Cadastro anterior — " + str(source, "name"), "phone": phone, "client_id": cid})
				seen[phone] = true
			}
		}
		rows, e := all(ctx, s.DB, s.Customers, "", "CLIENT#"+sourceID, "WHATSAPP#")
		if e != nil {
			return nil, e
		}
		for _, row := range rows {
			if !seen[str(row, "phone")] {
				contact := public(row)
				contact["client_id"] = cid
				contact["id"] = sourceID + ":" + str(row, "id")
				out = append(out, contact)
				seen[str(row, "phone")] = true
			}
		}
	}
	return Record{"client_id": cid, "client_name": str(c, "name"), "revision": revision(c), "primary_phone": str(c, "phone"), "items": out}, nil
}
func (s Service) SaveBillingContact(ctx context.Context, cid string, input BillingContactInput, user string) (Record, error) {
	c, err := s.billingCustomer(ctx, cid)
	if err != nil {
		return nil, err
	}
	if user == "" || input.ExpectedRevision == nil || *input.ExpectedRevision != revision(c) {
		return nil, fmt.Errorf("cliente alterado; atualize os contatos: %w", ErrConflict)
	}
	phone, err := billingPhone(input.Phone)
	if err != nil {
		return nil, err
	}
	input.Label = strings.TrimSpace(input.Label)
	if input.Label == "" {
		input.Label = "WhatsApp"
	}
	if !billingText(input.Label, 100) {
		return nil, fmt.Errorf("identificação de contato inválida")
	}
	existing, err := s.DB.Get(ctx, s.Customers, "CLIENT#"+cid, "WHATSAPP#"+phone)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return s.BillingContacts(ctx, cid)
	}
	r := record("CLIENT#"+cid, "WHATSAPP#"+phone, "billing_whatsapp_contact")
	merge(r, Record{"id": phone, "client_id": cid, "label": input.Label, "phone": phone, "created_by": user})
	old := revision(c)
	c["revision"], c["updated_at"], c["updated_by"] = old+1, now(), user
	if err = s.DB.Atomic(ctx, []Change{{Table: s.Customers, Item: r, Create: true}, {Table: s.Customers, Item: c, Revision: old}}); err != nil {
		return nil, err
	}
	return s.BillingContacts(ctx, cid)
}

func billingLineKey(item string, installment int64) string {
	return fmt.Sprintf("ROW#%s#%03d", item, installment)
}

// Resolve the same full-customer cent allocation as the payment spreadsheet, without
// fetching descriptions or brands. Never allocate a selected subset independently.
func (s Service) billingValidatedRows(ctx context.Context, oid string, input BillingActionInput) ([]Record, int64, error) {
	o, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
	if err != nil {
		return nil, 0, err
	}
	if o == nil {
		return nil, 0, fmt.Errorf("pedido não encontrado")
	}
	if err = operationAvailable(o); err != nil {
		return nil, 0, err
	}
	if input.ExpectedRevision == nil || *input.ExpectedRevision != revision(o) {
		return nil, 0, fmt.Errorf("pedido alterado; atualize os dados antes de registrar: %w", ErrConflict)
	}
	clients := map[string][]BillingLineInput{}
	for _, line := range input.Rows {
		clients[line.ClientID] = append(clients[line.ClientID], line)
	}
	if input.RecipientID != "" && len(clients[input.RecipientID]) == 0 {
		return nil, 0, fmt.Errorf("o contato destinatário deve pertencer a uma cliente da seleção")
	}
	rows, err := all(ctx, s.DB, s.Orders, "", "ORDER#"+oid, "ITEM#")
	if err != nil {
		return nil, 0, err
	}
	rows, err = s.committed(ctx, rows)
	if err != nil {
		return nil, 0, err
	}
	byClient := map[string][]Record{}
	for _, row := range rows {
		if len(clients[str(row, "client_id")]) > 0 {
			byClient[str(row, "client_id")] = append(byClient[str(row, "client_id")], row)
		}
	}
	prices := s.prices(ctx)
	snapshots := map[string]Record{}
	var total int64
	for cid, selection := range clients {
		customer, e := s.billingCustomer(ctx, cid)
		if e != nil {
			return nil, 0, e
		}
		units := byClient[cid]
		if len(units) == 0 {
			return nil, 0, fmt.Errorf("item não pertence a esta cliente e pedido")
		}
		count, e := s.receiptInstallments(ctx, oid, cid, units)
		if e != nil {
			return nil, 0, e
		}
		items := []Record{}
		var sale int64
		for _, row := range units {
			priced, e := prices.manual(row)
			if e != nil {
				return nil, 0, e
			}
			items = append(items, priced)
			sale += cents(priced, "sale_price_cents")
		}
		doc := Record{"items": items, "installments": count, "total_sale_price_cents": sale}
		dates, e := s.receiptDates(ctx, oid, cid)
		if e != nil {
			return nil, 0, e
		}
		if e = addInstallmentSchedule(doc, dates); e != nil {
			return nil, 0, e
		}
		if e = addPaymentAllocations(doc); e != nil {
			return nil, 0, e
		}
		byID := map[string]Record{}
		for _, item := range records(doc["items"]) {
			byID[str(item, "id")] = item
		}
		schedule := records(doc["installment_schedule"])
		for _, line := range selection {
			item := byID[line.ItemID]
			if item == nil || line.Installment < 1 || line.Installment > count || line.Amount == nil {
				return nil, 0, fmt.Errorf("item ou parcela inválida para esta cliente")
			}
			allocation, _ := item["payment_allocation"].(map[string]interface{})
			a := Record(allocation)
			amount := cents(a, "base_cents")
			if (line.Installment-1-cents(a, "extra_start")+count)%count < cents(a, "extra_cents") {
				amount++
			}
			due := str(schedule[line.Installment-1], "due_date")
			if *line.Amount != amount || line.DueDate != due {
				return nil, 0, fmt.Errorf("valor ou vencimento alterado; atualize a seleção: %w", ErrConflict)
			}
			key := billingLineKey(line.ItemID, line.Installment)
			if snapshots[key] != nil {
				return nil, 0, fmt.Errorf("parcela de item repetida na seleção")
			}
			snapshots[key] = Record{"client_id": cid, "client_name": str(customer, "name"), "item_id": line.ItemID, "installment": line.Installment,
				"amount_cents": amount, "due_date": due, "code": str(item, "code"), "color": str(item, "color"), "size": str(item, "size")}
			total += amount
			if total > 9007199254740991 {
				return nil, 0, fmt.Errorf("total excede a precisão suportada")
			}
		}
		current, e := s.billingCustomer(ctx, cid)
		if e != nil {
			return nil, 0, e
		}
		if revision(current) != revision(customer) {
			return nil, 0, fmt.Errorf("cliente alterado durante a consulta: %w", ErrConflict)
		}
	}
	current, err := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
	if err != nil {
		return nil, 0, err
	}
	if revision(current) != revision(o) {
		return nil, 0, fmt.Errorf("pedido alterado durante a consulta: %w", ErrConflict)
	}
	out := make([]Record, 0, len(input.Rows))
	for _, line := range input.Rows {
		out = append(out, snapshots[billingLineKey(line.ItemID, line.Installment)])
	}
	return out, total, nil
}

var billingRequestID = regexp.MustCompile(`^[a-zA-Z0-9-]{8,80}$`)

func (s Service) RecordBillingAction(ctx context.Context, oid string, input BillingActionInput, user string) (Record, error) {
	if user == "" || s.Logs == "" || !billingRequestID.MatchString(input.RequestID) || (input.Source != "copy" && input.Source != "whatsapp") ||
		strings.TrimSpace(input.Message) == "" || len(input.Message) > 1024*1024 || !utf8.ValidString(input.Message) ||
		len(input.Rows) < 1 || len(input.Rows) > 20000 || !billingText(input.Pix, 200) || !billingText(input.Phone, 50) || !billingText(input.PixKeyID, 100) {
		return nil, fmt.Errorf("ação inválida: informe mensagem, origem e entre 1 e 20000 parcelas (mensagem até 1 MB)")
	}
	if input.Source == "whatsapp" {
		if _, err := billingPhone(input.Phone); err != nil {
			return nil, err
		}
	}
	seen := map[string]bool{}
	clients := map[string]bool{}
	for _, line := range input.Rows {
		if line.ClientID == "" || line.ItemID == "" || !billingText(line.ClientID, 200) || !billingText(line.ItemID, 200) || line.Installment < 1 || line.Installment > 360 {
			return nil, fmt.Errorf("identidade de cliente, item ou parcela inválida")
		}
		key := billingLineKey(line.ItemID, line.Installment)
		if seen[key] || line.Amount == nil {
			return nil, fmt.Errorf("parcela repetida ou sem valor na seleção")
		}
		seen[key] = true
		clients[line.ClientID] = true
	}
	if input.RecipientID != "" && !clients[input.RecipientID] {
		return nil, fmt.Errorf("destinatária não pertence à seleção")
	}
	encoded, _ := json.Marshal(input)
	fingerprint := digest(encoded)
	pk := "BILLINGACTION#" + input.RequestID
	header, err := s.DB.Get(ctx, s.Logs, pk, "META")
	if err != nil {
		return nil, err
	}
	if header != nil {
		if str(header, "order_id") != oid || str(header, "created_by") != user || str(header, "fingerprint") != fingerprint {
			return nil, fmt.Errorf("identificador de registro já utilizado por outra ação: %w", ErrConflict)
		}
		if str(header, "status") == "complete" {
			return public(header), nil
		}
	}
	if header == nil {
		order, e := s.DB.Get(ctx, s.Orders, "ORDER#"+oid, "META")
		if e != nil {
			return nil, e
		}
		if order == nil {
			return nil, fmt.Errorf("pedido não encontrado")
		}
		if e = operationAvailable(order); e != nil {
			return nil, e
		}
		if input.ExpectedRevision == nil || *input.ExpectedRevision != revision(order) {
			return nil, fmt.Errorf("pedido alterado; atualize os dados: %w", ErrConflict)
		}
		header = record(pk, "META", "billing_action")
		merge(header, Record{"id": input.RequestID, "order_id": oid, "created_by": user, "fingerprint": fingerprint, "status": "pending", "revision": int64(1),
			"recorded_at": time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z"), "source": input.Source, "phone": input.Phone, "recipient_client_id": input.RecipientID,
			"pix": input.Pix, "pix_key_id": input.PixKeyID, "row_count": len(input.Rows), "total_cents": int64(0), "position": 0})
		if err = s.DB.Atomic(ctx, []Change{{Table: s.Logs, Item: header, Create: true}}); err != nil {
			if errors.Is(err, ErrConflict) {
				return s.RecordBillingAction(ctx, oid, input, user)
			}
			return nil, err
		}
	}
	// Process one customer and at most 250 lines per invocation. The API caller
	// resumes the same immutable request until complete; retries never restart
	// successful batches or double-count amounts. Publication is one transaction.
	ordered := append([]BillingLineInput{}, input.Rows...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].ClientID < ordered[j].ClientID })
	position := int(cents(header, "position"))
	end := position
	if position < 0 || position >= len(ordered) {
		return nil, fmt.Errorf("posição de registro inválida")
	}
	for end < len(ordered) && end-position < 250 && ordered[end].ClientID == ordered[position].ClientID {
		end++
	}
	batch := input
	batch.Rows = ordered[position:end]
	batch.RecipientID = ""
	rows, total, err := s.billingValidatedRows(ctx, oid, batch)
	if err != nil {
		return nil, err
	}
	total += cents(header, "total_cents")
	if total > 9007199254740991 {
		return nil, fmt.Errorf("total excede a precisão suportada")
	}
	staged := []Record{}
	for _, row := range rows {
		r := record(pk, billingLineKey(str(row, "item_id"), cents(row, "installment")), "billing_action_line")
		merge(r, row)
		merge(r, Record{"event_id": input.RequestID, "order_id": oid, "source": input.Source, "recorded_at": header["recorded_at"], "created_by": user})
		staged = append(staged, r)
	}
	chunks := 0
	for message := input.Message; len(message) > 0; chunks++ {
		end := len(message)
		if end > 64000 {
			end = 64000
			for !utf8.RuneStart(message[end]) {
				end--
			}
		}
		if position == 0 {
			r := record(pk, fmt.Sprintf("MESSAGE#%05d", chunks), "billing_message_chunk")
			r["text"] = message[:end]
			staged = append(staged, r)
		}
		message = message[end:]
	}
	if err = s.DB.BatchPut(ctx, s.Logs, staged); err != nil {
		return nil, err
	}
	completed := merge(Record{}, header)
	completed["revision"], completed["message_chunks"], completed["position"], completed["total_cents"] = revision(header)+1, chunks, end, total
	changes := []Change{{Table: s.Logs, Item: completed, Revision: revision(header)}}
	if end == len(ordered) {
		completed["status"] = "complete"
		when, _ := time.Parse(time.RFC3339Nano, str(header, "recorded_at"))
		index := record("BILLING#ORDER#"+oid, fmt.Sprintf("ACTION#%013d#%s", int64(9999999999999)-when.UnixMilli(), input.RequestID), "billing_action_index")
		for _, field := range []string{"id", "order_id", "recorded_at", "source", "created_by", "row_count", "total_cents", "phone", "recipient_client_id"} {
			index[field] = completed[field]
		}
		changes = append(changes, Change{Table: s.Orders, Item: index, Create: true})
	}
	if err = s.DB.Atomic(ctx, changes); err != nil {
		if errors.Is(err, ErrConflict) {
			current, e := s.DB.Get(ctx, s.Logs, pk, "META")
			if e == nil && str(current, "fingerprint") == fingerprint && revision(current) > revision(header) {
				return public(current), nil
			}
		}
		return nil, err
	}
	return public(completed), nil
}

type billingRecordsCursor struct {
	OrderID      string `json:"order_id"`
	ActionCursor string `json:"action_cursor"`
	ActionID     string `json:"action_id"`
	RowCursor    string `json:"row_cursor"`
}

func (s Service) BillingRecords(ctx context.Context, oid string, q map[string]string, limit int) (Record, error) {
	cursor := billingRecordsCursor{OrderID: oid}
	if q["cursor"] != "" {
		b, err := base64.RawURLEncoding.DecodeString(q["cursor"])
		if err != nil || json.Unmarshal(b, &cursor) != nil || cursor.OrderID != oid {
			return nil, fmt.Errorf("paginação de cobranças inválida")
		}
	}
	if cursor.ActionID == "" {
		actions, next, err := s.DB.Page(ctx, s.Orders, "", "BILLING#ORDER#"+oid, "ACTION#", 1, cursor.ActionCursor)
		if err != nil {
			return nil, err
		}
		if len(actions) == 0 {
			return Record{"items": []Record{}, "next_cursor": ""}, nil
		}
		cursor.ActionID, cursor.ActionCursor = str(actions[0], "id"), next
	}
	header, err := s.DB.Get(ctx, s.Logs, "BILLINGACTION#"+cursor.ActionID, "META")
	if err != nil {
		return nil, err
	}
	if header == nil || str(header, "order_id") != oid || str(header, "status") != "complete" {
		return nil, fmt.Errorf("registro de cobrança indisponível")
	}
	rows, next, err := s.DB.Page(ctx, s.Logs, "", str(header, "pk"), "ROW#", limit, cursor.RowCursor)
	if err != nil {
		return nil, err
	}
	items := []Record{}
	for _, row := range rows {
		items = append(items, public(row))
	}
	cursor.RowCursor = next
	if next == "" {
		cursor.ActionID = ""
	}
	nextCursor := ""
	if next != "" || cursor.ActionCursor != "" {
		b, _ := json.Marshal(cursor)
		nextCursor = base64.RawURLEncoding.EncodeToString(b)
	}
	return Record{"items": items, "next_cursor": nextCursor}, nil
}
func (s Service) BillingActions(ctx context.Context, oid string, q map[string]string, limit int) (Record, error) {
	rows, next, err := s.DB.Page(ctx, s.Orders, "", "BILLING#ORDER#"+oid, "ACTION#", limit, q["cursor"])
	if err != nil {
		return nil, err
	}
	items := []Record{}
	for _, row := range rows {
		items = append(items, public(row))
	}
	return Record{"items": items, "next_cursor": next}, nil
}
func (s Service) BillingAction(ctx context.Context, oid, id string) (Record, error) {
	header, err := s.DB.Get(ctx, s.Logs, "BILLINGACTION#"+id, "META")
	if err != nil {
		return nil, err
	}
	if header == nil || str(header, "order_id") != oid || str(header, "status") != "complete" {
		return nil, fmt.Errorf("registro não encontrado para este pedido")
	}
	chunks, err := all(ctx, s.DB, s.Logs, "", str(header, "pk"), "MESSAGE#")
	if err != nil {
		return nil, err
	}
	var message strings.Builder
	for _, chunk := range chunks {
		message.WriteString(str(chunk, "text"))
	}
	out := public(header)
	out["message"] = message.String()
	delete(out, "fingerprint")
	return out, nil
}

func billingRoute(ctx context.Context, s Service, req events.APIGatewayProxyRequest, p []string, q map[string]string, body []byte, user string, limit int) events.APIGatewayProxyResponse {
	if user == "" {
		return response(401, Record{"message": "faça login como administrador"})
	}
	decode := func(input interface{}) bool {
		d := json.NewDecoder(bytes.NewReader(body))
		d.DisallowUnknownFields()
		return d.Decode(input) == nil && d.Decode(new(interface{})) == io.EOF
	}
	var result Record
	var err error
	switch {
	case len(p) == 3 && p[0] == "orders-manual" && p[1] == "billing" && p[2] == "pix-keys" && req.HTTPMethod == "GET":
		result, err = s.BillingKeys(ctx)
	case len(p) == 3 && p[0] == "orders-manual" && p[1] == "billing" && p[2] == "pix-keys" && req.HTTPMethod == "POST":
		var in BillingKeyInput
		if !decode(&in) {
			return response(400, Record{"message": "JSON inválido ou campos não permitidos"})
		}
		result, err = s.SaveBillingKey(ctx, in, user)
	case len(p) == 3 && p[0] == "customers-manual" && p[2] == "whatsapp-contacts" && req.HTTPMethod == "GET":
		result, err = s.BillingContacts(ctx, p[1])
	case len(p) == 3 && p[0] == "customers-manual" && p[2] == "whatsapp-contacts" && req.HTTPMethod == "POST":
		var in BillingContactInput
		if !decode(&in) {
			return response(400, Record{"message": "JSON inválido ou campos não permitidos"})
		}
		result, err = s.SaveBillingContact(ctx, p[1], in, user)
	case len(p) == 3 && p[0] == "orders-manual" && p[2] == "billing-records" && req.HTTPMethod == "GET":
		result, err = s.BillingRecords(ctx, p[1], q, limit)
	case len(p) == 3 && p[0] == "orders-manual" && p[2] == "billing-actions" && req.HTTPMethod == "GET":
		result, err = s.BillingActions(ctx, p[1], q, limit)
	case len(p) == 4 && p[0] == "orders-manual" && p[2] == "billing-actions" && req.HTTPMethod == "GET":
		result, err = s.BillingAction(ctx, p[1], p[3])
	case len(p) == 3 && p[0] == "orders-manual" && p[2] == "billing-actions" && req.HTTPMethod == "POST":
		var in BillingActionInput
		if !decode(&in) {
			return response(400, Record{"message": "JSON inválido ou campos não permitidos"})
		}
		result, err = s.RecordBillingAction(ctx, p[1], in, user)
	default:
		return response(404, Record{"message": "rota não encontrada"})
	}
	if err != nil {
		status := 400
		message := err.Error()
		if errors.Is(err, ErrConflict) {
			status = 409
		}
		if _, ok := err.(interface{ Code() string }); ok {
			status = 500
			message = "falha ao acessar os registros de cobrança; tente novamente"
		}
		return response(status, Record{"message": message})
	}
	return response(200, result)
}
