package danfe

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/aws/aws-lambda-go/events"
)

var externalFields = []string{"name", "phone", "email", "cpf", "postal_code", "street", "number", "complement", "neighborhood", "city", "state", "referral_name"}
var externalID = regexp.MustCompile(`^[a-f0-9]{32}$`)
var numericContact = regexp.MustCompile(`^[0-9 ()./+\-]*$`)

type ExternalRegistrationRequest struct {
	RequestID    string `json:"request_id"`
	Website      string `json:"website"`
	Name         string `json:"name"`
	Phone        string `json:"phone"`
	Email        string `json:"email"`
	CPF          string `json:"cpf"`
	PostalCode   string `json:"postal_code"`
	Street       string `json:"street"`
	Number       string `json:"number"`
	Complement   string `json:"complement"`
	Neighborhood string `json:"neighborhood"`
	City         string `json:"city"`
	State        string `json:"state"`
	ReferralName string `json:"referral_name,omitempty"`
}
type ExternalLinkRequest struct {
	ClientID                 string   `json:"client_id"`
	ExpectedRevision         int64    `json:"expected_revision"`
	ExpectedCustomerRevision int64    `json:"expected_customer_revision"`
	Fields                   []string `json:"fields"`
}

func validCPF(value string) bool {
	if len(value) != 11 || strings.Trim(value, value[:1]) == "" {
		return false
	}
	for _, c := range value {
		if c < '0' || c > '9' {
			return false
		}
	}
	for end := 9; end <= 10; end++ {
		sum := 0
		for i := 0; i < end; i++ {
			sum += int(value[i]-'0') * (end + 1 - i)
		}
		digit := (sum * 10) % 11
		if digit == 10 {
			digit = 0
		}
		if digit != int(value[end]-'0') {
			return false
		}
	}
	return true
}
func validReferralName(value string) bool {
	return utf8.RuneCountInString(strings.TrimSpace(value)) <= 200 && strings.IndexFunc(value, unicode.IsControl) < 0
}

func validateExternalContact(input Record) (Record, error) {
	out := Record{}
	for _, field := range externalFields {
		value, ok := input[field].(string)
		if field == "referral_name" {
			if !ok || !validReferralName(value) {
				return nil, fmt.Errorf("indicação inválida (até 200 caracteres)")
			}
			out[field] = strings.TrimSpace(value)
			continue
		}
		if !ok || len(value) > 200 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
			return nil, fmt.Errorf("campo inválido: %s (até 200 caracteres)", field)
		}
		out[field] = strings.TrimSpace(value)
	}
	if str(out, "name") == "" {
		return nil, fmt.Errorf("informe o nome")
	}
	for _, field := range []string{"phone", "cpf", "postal_code"} {
		value := str(out, field)
		if !numericContact.MatchString(value) {
			return nil, fmt.Errorf("campo inválido: %s", field)
		}
		if value != "" && phoneDigits(value) == "" {
			return nil, fmt.Errorf("campo inválido: %s", field)
		}
		out[field] = phoneDigits(value)
	}
	if n := len(str(out, "phone")); n < 10 || n > 15 {
		return nil, fmt.Errorf("informe um telefone com DDD válido")
	}
	if value := str(out, "cpf"); value != "" && !validCPF(value) {
		return nil, fmt.Errorf("CPF inválido")
	}
	if value := str(out, "postal_code"); value != "" && len(value) != 8 {
		return nil, fmt.Errorf("CEP deve ter 8 dígitos")
	}
	if value := str(out, "email"); value != "" {
		address, err := mail.ParseAddress(value)
		parts := strings.SplitN(value, "@", 2)
		if err != nil || address.Address != value || len(parts) != 2 || !strings.Contains(parts[1], ".") {
			return nil, fmt.Errorf("e-mail inválido")
		}
	}
	out["state"] = strings.ToUpper(str(out, "state"))
	if value := str(out, "state"); value != "" && (len(value) != 2 || !strings.Contains("|AC|AL|AP|AM|BA|CE|DF|ES|GO|MA|MT|MS|MG|PA|PB|PR|PE|PI|RJ|RN|RS|RO|RR|SC|SP|SE|TO|", "|"+value+"|")) {
		return nil, fmt.Errorf("UF inválida")
	}
	return out, nil
}

func (s Service) SubmitExternalRegistration(ctx context.Context, in ExternalRegistrationRequest) (Record, error) {
	if !externalID.MatchString(in.RequestID) || in.Website != "" {
		return nil, fmt.Errorf("não foi possível enviar o cadastro; confira o formulário")
	}
	input := Record{"name": in.Name, "phone": in.Phone, "email": in.Email, "cpf": in.CPF, "postal_code": in.PostalCode, "street": in.Street, "number": in.Number, "complement": in.Complement, "neighborhood": in.Neighborhood, "city": in.City, "state": in.State, "referral_name": in.ReferralName}
	data, err := validateExternalContact(input)
	if err != nil {
		return nil, err
	}
	// Keep retries from older forms compatible with their original payload hash.
	if str(data, "referral_name") == "" {
		delete(data, "referral_name")
	}
	b, _ := json.Marshal(data)
	hash := digest(b)
	receipt := Record{"id": in.RequestID, "message": "Cadastro enviado com sucesso! Obrigado por preencher seus dados. Nossa equipe fará a conferência."}
	existing, err := s.DB.Get(ctx, s.Customers, "EXTERNAL#"+in.RequestID, "META")
	if err != nil {
		return nil, err
	}
	if existing != nil {
		if str(existing, "payload_hash") != hash {
			return nil, fmt.Errorf("este envio já foi recebido com outros dados; inicie um novo preenchimento")
		}
		return receipt, nil
	}
	r := merge(record("EXTERNAL#"+in.RequestID, "META", "external_registration"), data)
	merge(r, Record{"id": in.RequestID, "status": "pending", "revision": int64(1), "payload_hash": hash, "g1pk": "EXTERNAL_REGISTRATIONS", "g1sk": str(r, "created_at") + "#" + in.RequestID, "g2pk": "EXTERNAL_REGISTRATIONS#pending", "g2sk": str(r, "created_at") + "#" + in.RequestID})
	if err = s.DB.Put(ctx, s.Customers, r, true); errors.Is(err, ErrConflict) {
		existing, err = s.DB.Get(ctx, s.Customers, "EXTERNAL#"+in.RequestID, "META")
		if err == nil && str(existing, "payload_hash") != hash {
			return nil, ErrConflict
		}
	}
	return receipt, err
}
func (s Service) ExternalRegistration(ctx context.Context, id string) (Record, error) {
	if !externalID.MatchString(id) {
		return nil, fmt.Errorf("preenchimento inválido")
	}
	r, err := s.DB.Get(ctx, s.Customers, "EXTERNAL#"+id, "META")
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, fmt.Errorf("preenchimento não encontrado")
	}
	return r, nil
}
func externalSafe(r Record) Record {
	out := public(r)
	delete(out, "payload_hash")
	delete(out, "link_request_hash")
	return out
}

func (s Service) ListExternalRegistrations(ctx context.Context, q map[string]string, limit int) (Record, error) {
	clean := Record{}
	for _, field := range []string{"name", "phone", "cpf", "created_from", "created_to", "status"} {
		v := strings.TrimSpace(q[field])
		if len(v) > 200 || strings.IndexFunc(v, unicode.IsControl) >= 0 {
			return nil, fmt.Errorf("filtro inválido: %s", field)
		}
		clean[field] = v
	}
	status := str(clean, "status")
	if status != "" && status != "pending" && status != "linked" {
		return nil, fmt.Errorf("situação inválida")
	}
	for _, field := range []string{"phone", "cpf"} {
		v := str(clean, field)
		if v != "" && (!numericContact.MatchString(v) || phoneDigits(v) == "") {
			return nil, fmt.Errorf("filtro inválido: %s", field)
		}
		clean[field] = phoneDigits(v)
	}
	for _, field := range []string{"created_from", "created_to"} {
		if v := str(clean, field); v != "" {
			if _, err := time.Parse("2006-01-02", v); err != nil {
				return nil, fmt.Errorf("data inválida")
			}
		}
	}
	if str(clean, "created_from") != "" && str(clean, "created_to") != "" && str(clean, "created_from") > str(clean, "created_to") {
		return nil, fmt.Errorf("período inválido")
	}
	b, _ := json.Marshal(clean)
	scope := digest(b)
	cursor := ""
	if q["cursor"] != "" {
		var c orderItemsCursor
		b, err := base64.RawURLEncoding.DecodeString(q["cursor"])
		if err != nil || json.Unmarshal(b, &c) != nil || c.Scope != scope || c.Position == "" {
			return nil, fmt.Errorf("paginação inválida; atualize a busca")
		}
		cursor = c.Position
	}
	index, pk := "g1", "EXTERNAL_REGISTRATIONS"
	if status != "" {
		index, pk = "g2", "EXTERNAL_REGISTRATIONS#"+status
	}
	out := []Record{}
	for pages := 0; pages < 20 && len(out) < limit; pages++ {
		rows, next, err := s.DB.Page(ctx, s.Customers, index, pk, "", limit-len(out), cursor)
		if err != nil {
			return nil, err
		}
		keys := []Record{}
		for _, r := range rows {
			keys = append(keys, Record{"pk": str(r, "pk"), "sk": "META"})
		}
		current, err := s.DB.BatchGet(ctx, s.Customers, keys)
		if err != nil {
			return nil, err
		}
		byID := map[string]Record{}
		for _, r := range current {
			byID[str(r, "id")] = r
		}
		for _, row := range rows {
			r := byID[str(row, "id")]
			if r == nil || str(r, "entity_type") != "external_registration" {
				continue
			}
			created, err := time.Parse(time.RFC3339Nano, str(r, "created_at"))
			if err != nil {
				continue
			}
			day := created.In(time.FixedZone("America/Sao_Paulo", -3*3600)).Format("2006-01-02")
			if (status != "" && str(r, "status") != status) || !itemSearch(str(r, "name"), str(clean, "name")) || !strings.Contains(str(r, "phone"), str(clean, "phone")) || !strings.Contains(str(r, "cpf"), str(clean, "cpf")) || (str(clean, "created_from") != "" && day < str(clean, "created_from")) || (str(clean, "created_to") != "" && day > str(clean, "created_to")) {
				continue
			}
			out = append(out, externalSafe(r))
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
	return Record{"items": out, "next_cursor": next}, nil
}

func (s Service) LinkExternalRegistration(ctx context.Context, id string, in ExternalLinkRequest, user string) (Record, error) {
	if in.ClientID == "" || len(in.ClientID) > 200 || strings.IndexFunc(in.ClientID, unicode.IsControl) >= 0 || len(in.Fields) > len(externalFields) {
		return nil, fmt.Errorf("vinculação inválida")
	}
	canonicalFields := append([]string{}, in.Fields...)
	sort.Strings(canonicalFields)
	canonical := in
	canonical.Fields = canonicalFields
	b, _ := json.Marshal(canonical)
	requestHash := digest(b)
	r, err := s.ExternalRegistration(ctx, id)
	if err != nil {
		return nil, err
	}
	if str(r, "status") == "linked" {
		if str(r, "client_id") == in.ClientID && str(r, "link_request_hash") == requestHash {
			return externalSafe(r), nil
		}
		return nil, fmt.Errorf("preenchimento já vinculado; atualize a consulta: %w", ErrConflict)
	}
	if in.ClientID == "" || revision(r) != in.ExpectedRevision {
		return nil, ErrConflict
	}
	c, err := s.DB.Get(ctx, s.Customers, "CLIENT#"+in.ClientID, "META")
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, fmt.Errorf("cliente não encontrada")
	}
	if err = operationAvailable(c); err != nil {
		return nil, err
	}
	allowed := map[string]bool{}
	for _, f := range externalFields {
		allowed[f] = true
	}
	patch := Record{"expected_revision": in.ExpectedCustomerRevision}
	seen := map[string]bool{}
	if len(in.Fields) > len(externalFields) {
		return nil, fmt.Errorf("campos inválidos")
	}
	for _, f := range in.Fields {
		if !allowed[f] || seen[f] || str(r, f) == "" {
			return nil, fmt.Errorf("campo de vinculação inválido: %s", f)
		}
		seen[f] = true
		patch[f] = str(r, f)
	}
	oldRevision := revision(c)
	c, _, err = prepareCustomerUpdate(c, patch, user)
	if err != nil {
		return nil, err
	}
	r["status"] = "linked"
	r["client_id"] = in.ClientID
	r["linked_customer_name"] = str(c, "name")
	r["linked_by"] = user
	r["linked_at"] = now()
	r["linked_fields"] = in.Fields
	r["link_request_hash"] = requestHash
	r["revision"] = revision(r) + 1
	r["g2pk"] = "EXTERNAL_REGISTRATIONS#linked"
	changes := []Change{{Table: s.Customers, Item: c, Revision: oldRevision}, {Table: s.Customers, Item: r, Revision: in.ExpectedRevision}, s.logChange("external_registration_linked", id, user, Record{"client_id": in.ClientID, "fields": in.Fields})}
	if err = s.DB.Atomic(ctx, changes); err != nil {
		return nil, err
	}
	return externalSafe(r), nil
}

func externalRegistrationRoute(ctx context.Context, s Service, req events.APIGatewayProxyRequest, p []string, q map[string]string, body []byte, user string, limit int) events.APIGatewayProxyResponse {
	publicSubmit := req.HTTPMethod == "POST" && len(p) == 1 && p[0] == "public-customer-registrations"
	if !publicSubmit && user == "" {
		return response(401, Record{"message": "acesso restrito ao administrador"})
	}
	var result Record
	var err error
	decode := func(out interface{}) bool {
		d := json.NewDecoder(bytes.NewReader(body))
		d.DisallowUnknownFields()
		return len(body) <= 8192 && d.Decode(out) == nil && d.Decode(new(interface{})) == io.EOF
	}
	switch {
	case publicSubmit:
		var in ExternalRegistrationRequest
		if !decode(&in) {
			return response(400, Record{"message": "formulário inválido ou excede o tamanho permitido"})
		}
		result, err = s.SubmitExternalRegistration(ctx, in)
	case req.HTTPMethod == "GET" && len(p) == 1 && p[0] == "external-registrations":
		result, err = s.ListExternalRegistrations(ctx, q, limit)
	case req.HTTPMethod == "GET" && len(p) == 2 && p[0] == "external-registrations":
		var r Record
		r, err = s.ExternalRegistration(ctx, p[1])
		if err == nil {
			result = externalSafe(r)
		}
	case req.HTTPMethod == "POST" && len(p) == 3 && p[0] == "external-registrations" && p[2] == "link":
		var in ExternalLinkRequest
		if !decode(&in) {
			return response(400, Record{"message": "vinculação inválida"})
		}
		result, err = s.LinkExternalRegistration(ctx, p[1], in, user)
	default:
		return response(404, Record{"message": "rota não encontrada"})
	}
	if errors.Is(err, ErrConflict) {
		return response(409, Record{"message": "Os dados foram alterados ou o envio já foi recebido. Atualize a consulta antes de tentar novamente."})
	}
	if err != nil {
		if _, ok := err.(interface{ Code() string }); ok {
			return response(500, Record{"message": "não foi possível salvar ou consultar os dados; tente novamente"})
		}
		return response(400, Record{"message": err.Error()})
	}
	return response(200, result)
}
