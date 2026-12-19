package danfe

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

func phoneDigits(value string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, value)
}

func customerListMatches(r Record, q map[string]string) bool {
	if str(r, "merged_into") != "" {
		return false
	}
	if q["status"] != "" && str(r, "status") != q["status"] {
		return false
	}
	for _, key := range []string{"name", "neighborhood", "city"} {
		if !itemSearch(str(r, key), q[key]) {
			return false
		}
	}
	if q["state"] != "" && normalized(str(r, "state")) != normalized(q["state"]) {
		return false
	}
	if q["phone"] != "" && !strings.Contains(phoneDigits(str(r, "phone")), phoneDigits(q["phone"])) {
		return false
	}
	if q["cpf"] != "" && !strings.Contains(phoneDigits(str(r, "cpf")), phoneDigits(q["cpf"])) {
		return false
	}
	if q["q"] != "" && !itemSearch(str(r, "name"), q["q"]) {
		digits := phoneDigits(q["q"])
		if digits == "" || !strings.Contains(phoneDigits(str(r, "phone")), digits) {
			return false
		}
	}
	return true
}

func (s Service) ListCustomers(ctx context.Context, q map[string]string, limit int) (Record, error) {
	filters := Record{"resource": "customers-manual"}
	clean := map[string]string{"cursor": q["cursor"]}
	for _, key := range []string{"q", "name", "phone", "cpf", "neighborhood", "city", "state", "status"} {
		value := strings.TrimSpace(q[key])
		if len(value) > 200 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
			return nil, fmt.Errorf("filtro de cliente inválido: %s", key)
		}
		filters[key] = value
		clean[key] = value
	}
	q = clean
	if q["status"] != "" && q["status"] != "draft" && q["status"] != "complete" {
		return nil, fmt.Errorf("situação de cliente inválida")
	}
	if q["phone"] != "" && phoneDigits(q["phone"]) == "" {
		return nil, fmt.Errorf("informe os números do telefone")
	}
	if q["cpf"] != "" && (!numericContact.MatchString(q["cpf"]) || phoneDigits(q["cpf"]) == "") {
		return nil, fmt.Errorf("informe os números do CPF")
	}
	if state := normalized(q["state"]); state != "" && (len(state) != 2 || strings.IndexFunc(state, func(r rune) bool { return r < 'A' || r > 'Z' }) >= 0) {
		return nil, fmt.Errorf("UF deve ter duas letras")
	}
	b, _ := json.Marshal(filters)
	scope, cursor := digest(b), ""
	if q["cursor"] != "" {
		var c orderItemsCursor
		b, err := base64.RawURLEncoding.DecodeString(q["cursor"])
		if err != nil || json.Unmarshal(b, &c) != nil || c.Scope != scope || c.Position == "" {
			return nil, fmt.Errorf("paginação inválida para estes filtros; atualize a busca")
		}
		cursor = c.Position
	}
	out := []Record{}
	for pages := 0; pages < 20 && len(out) < limit; pages++ {
		rows, next, err := s.DB.Page(ctx, s.Customers, "g1", "CUSTOMERS", "", limit-len(out), cursor)
		if err != nil {
			return nil, err
		}
		keys := []Record{}
		for _, r := range rows {
			keys = append(keys, Record{"pk": str(r, "pk"), "sk": str(r, "sk")})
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
			if r := byID[str(row, "id")]; r != nil && customerListMatches(r, q) {
				out = append(out, public(r))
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
	return Record{"items": out, "next_cursor": next}, nil
}
