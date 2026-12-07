package danfe

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

type Record map[string]interface{}

func str(r Record, key string) string { v, _ := r[key].(string); return v }
func normalized(s string) string      { return strings.ToUpper(strings.Join(strings.Fields(s), " ")) }
func digest(b []byte) string          { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func missingCell(s string) bool {
	switch normalized(s) {
	case "", "NULL", "NULO", "NONE":
		return true
	}
	return false
}
func normalizedSize(s string) string {
	s = normalized(s)
	if missingCell(s) || s == "X" || regexp.MustCompile(`^0+(?:[.,]0+)?$`).MatchString(s) {
		return "U"
	}
	return s
}
func numericCode(s string) string {
	s = normalized(s)
	if regexp.MustCompile(`^[0-9]+$`).MatchString(s) {
		v := strings.TrimLeft(s, "0")
		if v == "" {
			return "0"
		}
		return v
	}
	return s
}
func variant(code, size, color string) string {
	return normalized(code) + "#" + sizeKey(size) + "#" + numericCode(color)
}

// Compare numeric sizes without padding while preserving the original display
// value and every fiscal tag (e.g. XML size 01 matches CSV size 1).
func sizeKey(size string) string {
	return numericCode(normalizedSize(size))
}

func productIdentity(code string) string {
	parts := strings.Split(code, ".")
	if len(parts) == 4 {
		parts[2] = sizeKey(parts[2])
		return strings.Join(parts, ".")
	}
	return code
}

// Money is stored in cents. Never pass currency through floating point arithmetic.
func money(s string) (int64, error) {
	if missingCell(s) {
		return 0, nil
	}
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "R$"))
	if strings.Contains(s, ",") {
		s = strings.ReplaceAll(s, ".", "")
		s = strings.ReplaceAll(s, ",", ".")
	}
	if !regexp.MustCompile(`^[0-9]+(?:\.[0-9]{1,2})?$`).MatchString(s) {
		return 0, fmt.Errorf("valor monetário inválido: %s", s)
	}
	p := strings.SplitN(s, ".", 2)
	whole, err := strconv.ParseInt(p[0], 10, 64)
	if err != nil || whole > 1000000000 {
		return 0, fmt.Errorf("valor fora do limite")
	}
	fraction := "00"
	if len(p) == 2 {
		fraction = (p[1] + "0")[:2]
	}
	cents, _ := strconv.ParseInt(fraction, 10, 64)
	return whole*100 + cents, nil
}

type CSVLine struct {
	Line           int     `json:"line"`
	Code           string  `json:"code"`
	Color          string  `json:"color"`
	Size           string  `json:"size"`
	Value          string  `json:"value"`
	ValueCents     int64   `json:"value_cents"`
	CostPriceCents int64   `json:"cost_price_cents"`
	SalePriceCents int64   `json:"sale_price_cents"`
	SpreadPercent  float64 `json:"spread_percent"`
	PriceSource    string  `json:"price_source"`
	Client         string  `json:"client"`
	OriginalClient string  `json:"original_client"`
	Notes          string  `json:"notes"`
}
type CSVPreview struct {
	TotalRows    int       `json:"total_rows"`
	Rows         []CSVLine `json:"rows"`
	Clients      []string  `json:"clients"`
	Errors       []string  `json:"errors"`
	RepeatedRows int       `json:"repeated_rows"`
}

func decodeCSV(b []byte) string {
	if utf8.Valid(b) {
		return strings.TrimPrefix(string(b), "\ufeff")
	}
	// Windows-1252 exports from Excel, including accented Portuguese names.
	cp := []rune("€\u0081‚ƒ„…†‡ˆ‰Š‹Œ\u008dŽ\u008f\u0090‘’“”•–—˜™š›œ\u009džŸ")
	var out strings.Builder
	for _, c := range b {
		if c >= 128 && c <= 159 {
			out.WriteRune(cp[int(c)-128])
		} else {
			out.WriteRune(rune(c))
		}
	}
	return out.String()
}
func ParseCSV(b []byte) (CSVPreview, error) {
	p := CSVPreview{Rows: []CSVLine{}, Clients: []string{}, Errors: []string{}}
	s := decodeCSV(b)
	first := strings.SplitN(s, "\n", 2)[0]
	sep := ';'
	if strings.Count(first, "\t") > strings.Count(first, ";") {
		sep = '\t'
	} else if !strings.Contains(first, ";") && !strings.Contains(first, "\t") {
		sep = ','
	}
	r := csv.NewReader(strings.NewReader(s))
	r.Comma = sep
	r.FieldsPerRecord = -1
	header, err := r.Read()
	if err != nil {
		return p, fmt.Errorf("cabeçalho CSV inválido: %w", err)
	}
	idx := map[string]int{}
	for i, h := range header {
		h = normalized(h)
		h = strings.NewReplacer("Ó", "O", "Ô", "O", "Á", "A", "Í", "I").Replace(h)
		if h != "" {
			if _, exists := idx[h]; exists {
				return p, fmt.Errorf("coluna repetida: %s", h)
			}
			idx[h] = i
		}
	}
	for _, k := range []string{"COD ROUPA", "COD COR", "TAMANHO", "CLIENTE"} {
		if _, ok := idx[k]; !ok {
			return p, fmt.Errorf("coluna obrigatória ausente: %s", k)
		}
	}
	seen, names := map[string]bool{}, map[string]bool{}
	for {
		row, e := r.Read()
		if e == io.EOF {
			break
		}
		if e != nil {
			return p, fmt.Errorf("CSV inválido: %w", e)
		}
		line, _ := r.FieldPos(0)
		if strings.TrimSpace(strings.Join(row, "")) == "" {
			continue
		}
		p.TotalRows++
		if p.TotalRows > 5000 {
			return p, fmt.Errorf("limite de 5000 linhas por arquivo")
		}
		get := func(k string) string {
			i, exists := idx[k]
			if exists && i < len(row) {
				return strings.TrimSpace(row[i])
			}
			return ""
		}
		v := CSVLine{Line: line, Code: get("COD ROUPA"), Color: get("COD COR"), Size: normalizedSize(get("TAMANHO")), Value: get("VALOR"), Client: normalized(get("CLIENTE")), OriginalClient: get("CLIENTE")}
		if missingCell(v.Value) {
			v.Value = "0"
		}
		if v.Client != "" && !names[v.Client] {
			p.Clients = append(p.Clients, v.Client)
			names[v.Client] = true
		}
		if len(v.Code) > 64 || len(v.Color) > 64 || len(v.Size) > 32 || len(v.Client) > 200 || strings.ContainsAny(v.Code+v.Color+v.Size, "#\x00") {
			p.Errors = append(p.Errors, fmt.Sprintf("Linha %d: código, tamanho ou nome inválido ou muito longo", line))
			continue
		}
		if v.Code == "" || v.Color == "" || v.Client == "" {
			p.Errors = append(p.Errors, fmt.Sprintf("Linha %d: roupa, cor e cliente são obrigatórios", line))
			continue
		}
		v.ValueCents, e = money(v.Value)
		if e != nil {
			p.Errors = append(p.Errors, fmt.Sprintf("Linha %d: %v", line, e))
			continue
		}
		var notes []string
		for i, value := range row {
			used := false
			for _, k := range []string{"COD ROUPA", "COD COR", "TAMANHO", "VALOR", "CLIENTE"} {
				if column, exists := idx[k]; exists && column == i {
					used = true
				}
			}
			if !used && strings.TrimSpace(value) != "" {
				notes = append(notes, strings.TrimSpace(value))
			}
		}
		v.Notes = strings.Join(notes, " | ")
		if len(v.Notes) > 2000 {
			p.Errors = append(p.Errors, fmt.Sprintf("Linha %d: observação excede 2000 caracteres", line))
			continue
		}
		key := strings.Join([]string{v.Code, v.Color, v.Size, strconv.FormatInt(v.ValueCents, 10), v.Client}, "\x00")
		if seen[key] {
			p.RepeatedRows++
		}
		seen[key] = true
		if !names[v.Client] {
			p.Clients = append(p.Clients, v.Client)
			names[v.Client] = true
		}
		p.Rows = append(p.Rows, v)
	}
	if len(p.Rows) == 0 && len(p.Errors) == 0 {
		return p, fmt.Errorf("CSV sem pedidos")
	}
	if len(p.Clients) > 200 {
		return p, fmt.Errorf("limite de 200 clientes diferentes por arquivo; divida o CSV em partes")
	}
	return p, nil
}

type XMLNode struct {
	Name     xml.Name   `xml:"-"`
	Attrs    []xml.Attr `xml:"-"`
	Text     string     `xml:"-"`
	Children []XMLNode  `xml:"-"`
}

func (n *XMLNode) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	n.Name, n.Attrs = start.Name, start.Attr
	for {
		t, e := d.Token()
		if e != nil {
			return e
		}
		switch v := t.(type) {
		case xml.StartElement:
			var child XMLNode
			if e = d.DecodeElement(&child, &v); e != nil {
				return e
			}
			n.Children = append(n.Children, child)
		case xml.CharData:
			n.Text += string(v)
		case xml.Directive:
			return fmt.Errorf("diretivas XML não são aceitas")
		case xml.EndElement:
			return nil
		}
	}
}
func (n XMLNode) child(name string) XMLNode {
	for _, c := range n.Children {
		if c.Name.Local == name {
			return c
		}
	}
	return XMLNode{}
}
func (n XMLNode) value(name string) string { return strings.TrimSpace(n.child(name).Text) }
func (n XMLNode) attr(name string) string {
	for _, a := range n.Attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}
func (n XMLNode) object() interface{} {
	if len(n.Children) == 0 && len(n.Attrs) == 0 {
		return strings.TrimSpace(n.Text)
	}
	m := Record{}
	for _, a := range n.Attrs {
		if a.Name.Local != "xmlns" {
			m["@"+a.Name.Local] = a.Value
		}
	}
	for _, c := range n.Children {
		k := c.Name.Local
		v := c.object()
		if old, ok := m[k]; ok {
			if list, yes := old.([]interface{}); yes {
				m[k] = append(list, v)
			} else {
				m[k] = []interface{}{old, v}
			}
		} else {
			m[k] = v
		}
	}
	if strings.TrimSpace(n.Text) != "" {
		m["#text"] = strings.TrimSpace(n.Text)
	}
	return m
}

type Invoice struct {
	Key      string   `json:"key"`
	Header   Record   `json:"header"`
	Items    []Record `json:"items"`
	Warnings []string `json:"warnings"`
}

func ParseXML(b []byte) (Invoice, error) {
	out := Invoice{Items: []Record{}, Header: Record{}, Warnings: []string{}}
	if bytes.Contains(bytes.ToUpper(b), []byte("<!DOCTYPE")) || bytes.Contains(bytes.ToUpper(b), []byte("<!ENTITY")) {
		return out, fmt.Errorf("DTD/entidades XML não são aceitos")
	}
	d := xml.NewDecoder(bytes.NewReader(b))
	var root XMLNode
	if e := d.Decode(&root); e != nil {
		return out, fmt.Errorf("XML inválido: %w", e)
	}
	for {
		token, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return out, e
		}
		if text, ok := token.(xml.CharData); !ok || strings.TrimSpace(string(text)) != "" {
			return out, fmt.Errorf("conteúdo após o XML")
		}
	}
	if root.Name.Space != "http://www.portalfiscal.inf.br/nfe" || (root.Name.Local != "nfeProc" && root.Name.Local != "NFe") {
		return out, fmt.Errorf("selecione um XML NF-e (nfeProc ou NFe)")
	}
	nfe := root
	if root.Name.Local == "nfeProc" {
		nfe = root.child("NFe")
	}
	info := nfe.child("infNFe")
	if info.attr("versao") != "4.00" {
		return out, fmt.Errorf("versão da NF-e não suportada; utilize XML 4.00")
	}
	out.Key = strings.TrimPrefix(info.attr("Id"), "NFe")
	if !regexp.MustCompile(`^[0-9]{44}$`).MatchString(out.Key) {
		return out, fmt.Errorf("chave de acesso inválida")
	}
	for _, c := range info.Children {
		if c.Name.Local != "det" {
			out.Header[c.Name.Local] = c.object()
			continue
		}
		prod := c.child("prod")
		parts := strings.Split(prod.value("cProd"), ".")
		item := Record{"nItem": c.attr("nItem"), "prod": prod.object(), "cProd": prod.value("cProd"), "cEAN": prod.value("cEAN"), "cEANTrib": prod.value("cEANTrib"), "xProd": prod.value("xProd"), "qCom": prod.value("qCom"), "vUnCom": prod.value("vUnCom"), "vProd": prod.value("vProd")}
		if len(parts) == 4 && parts[1] != "" && parts[2] != "" && parts[3] != "" && len(parts[1]) <= 64 && len(parts[2]) <= 32 && len(parts[3]) <= 64 && !strings.ContainsAny(strings.Join(parts, ""), "#\x00") {
			item["supplier_prefix"] = parts[0]
			item["code"] = parts[1]
			item["size"] = normalizedSize(parts[2])
			item["color"] = parts[3]
			item["variant"] = variant(parts[1], parts[2], parts[3])
		} else {
			out.Warnings = append(out.Warnings, "cProd fora do padrão: "+prod.value("cProd"))
		}
		if item["nItem"] == "" {
			return out, fmt.Errorf("item sem nItem")
		}
		out.Items = append(out.Items, item)
	}
	out.Header["version"] = info.attr("versao")
	out.Header["protocol"] = root.child("protNFe").object()
	status := root.child("protNFe").child("infProt").value("cStat")
	if root.Name.Local == "nfeProc" && status != "100" && status != "150" {
		return out, fmt.Errorf("protocolo sem autorização: %s", status)
	}
	if root.Name.Local == "nfeProc" && root.child("protNFe").child("infProt").value("chNFe") != out.Key {
		return out, fmt.Errorf("chave do protocolo diverge da NF-e")
	}
	if root.Name.Local == "NFe" {
		out.Warnings = append(out.Warnings, "XML sem protocolo de autorização; autenticidade fiscal não verificada")
	}
	seen := map[string]bool{}
	for _, i := range out.Items {
		n := str(i, "nItem")
		if seen[n] {
			return out, fmt.Errorf("nItem repetido: %s", n)
		}
		seen[n] = true
	}
	if len(out.Items) == 0 {
		return out, fmt.Errorf("nota sem produtos")
	}
	for _, value := range append([]interface{}{out.Header}, recordsAsInterfaces(out.Items)...) {
		encoded, _ := json.Marshal(value)
		if len(encoded) > 300*1024 {
			return out, fmt.Errorf("cabeçalho ou item excede 300 KB")
		}
	}
	return out, nil
}

func recordsAsInterfaces(rows []Record) []interface{} {
	out := make([]interface{}, len(rows))
	for i, r := range rows {
		out[i] = r
	}
	return out
}
