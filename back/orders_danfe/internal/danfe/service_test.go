package danfe

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

type memoryStore struct {
	data      map[string]Record
	failAfter int
	writes    int
	retry     bool
}

func (m *memoryStore) Atomic(ctx context.Context, changes []Change) error {
	explicit := map[string]bool{}
	for _, c := range changes {
		if str(c.Item, "sk") == "META" {
			explicit[c.Table+"|"+str(c.Item, "pk")] = true
		}
	}
	guards := []Change{}
	for _, c := range changes {
		pk := str(c.Item, "pk")
		k := c.Table + "|" + pk
		if strings.HasPrefix(pk, "ORDER#") && str(c.Item, "sk") != "META" && !explicit[k] {
			explicit[k] = true
			o, _ := m.Get(ctx, c.Table, pk, "META")
			if o == nil {
				return ErrConflict
			}
			old := revision(o)
			o["revision"] = old + 1
			guards = append(guards, Change{Table: c.Table, Item: o, Revision: old, OperationID: c.OperationID})
		}
	}
	changes = append(append([]Change{}, changes...), guards...)
	for _, c := range changes {
		old, _ := m.Get(ctx, c.Table, str(c.Item, "pk"), str(c.Item, "sk"))
		if (c.Create && old != nil) || (!c.Create && (old == nil || revision(old) != c.Revision)) {
			return ErrConflict
		}
		if !c.Create && str(c.Item, "sk") == "META" && (strings.HasPrefix(str(c.Item, "pk"), "ORDER#") || strings.HasPrefix(str(c.Item, "pk"), "CLIENT#")) {
			if str(old, "merge_operation_id") != c.OperationID || (c.OperationID == "" && str(old, "merged_into") != "") {
				return ErrConflict
			}
		}
		if strings.HasPrefix(str(c.Item, "pk"), "ORDER#") && str(c.Item, "sk") != "META" {
			order, _ := m.Get(ctx, c.Table, str(c.Item, "pk"), "META")
			if str(order, "merge_operation_id") != c.OperationID {
				return ErrConflict
			}
		}
	}
	// Match the real transaction: an injected storage failure cannot publish a prefix.
	if m.failAfter > 0 && m.writes+len(changes) >= m.failAfter {
		return fmt.Errorf("injected write failure")
	}
	for _, c := range changes {
		if e := m.Put(ctx, c.Table, c.Item, false); e != nil {
			return e
		}
	}
	return nil
}
func (m *memoryStore) BatchGet(ctx context.Context, table string, keys []Record) ([]Record, error) {
	out := []Record{}
	for _, k := range keys {
		r, e := m.Get(ctx, table, str(k, "pk"), str(k, "sk"))
		if e != nil {
			return nil, e
		}
		if r != nil {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memoryStore) BatchPut(ctx context.Context, table string, rows []Record) error {
	for _, r := range rows {
		if e := m.Put(ctx, table, r, false); e != nil {
			return e
		}
	}
	return nil
}

func (m *memoryStore) Get(_ context.Context, t, p, k string) (Record, error) {
	return clone(m.data[t+"|"+p+"|"+k]), nil
}
func clone(r Record) Record {
	if r == nil {
		return nil
	}
	v := Record{}
	for k, x := range r {
		v[k] = x
	}
	return v
}
func (m *memoryStore) Put(_ context.Context, t string, r Record, create bool) error {
	m.writes++
	if m.failAfter > 0 && m.writes >= m.failAfter {
		return fmt.Errorf("injected write failure")
	}
	k := t + "|" + str(r, "pk") + "|" + str(r, "sk")
	if create && m.data[k] != nil {
		return ErrConflict
	}
	m.data[k] = clone(r)
	return nil
}
func (m *memoryStore) Page(_ context.Context, t, index, pk, prefix string, limit int, cursor string) ([]Record, string, error) {
	p, s := "pk", "sk"
	if index != "" {
		p = index + "pk"
		s = index + "sk"
	}
	if index == "product-id" {
		p, s = "product_id", "id"
	}
	list := []Record{}
	for k, r := range m.data {
		if strings.HasPrefix(k, t+"|") && str(r, p) == pk && strings.HasPrefix(str(r, s), prefix) {
			list = append(list, clone(r))
		}
	}
	sort.Slice(list, func(i, j int) bool { return str(list[i], s) > str(list[j], s) })
	start, _ := strconv.Atoi(cursor)
	if start > len(list) {
		return nil, "", fmt.Errorf("bad cursor")
	}
	end := start + limit
	next := ""
	if end < len(list) {
		next = strconv.Itoa(end)
	} else {
		end = len(list)
	}
	return list[start:end], next, nil
}
func (m *memoryStore) Acquire(ctx context.Context, t string, r Record, owner string) error {
	k := t + "|" + str(r, "pk") + "|" + str(r, "sk")
	if old := m.data[k]; old != nil && (str(old, "status") == "complete" || !m.retry) {
		return ErrConflict
	}
	r["status"] = "processing"
	r["owner"] = owner
	return m.Put(ctx, t, r, false)
}
func (m *memoryStore) Finish(ctx context.Context, t string, r Record, owner string) error {
	old, _ := m.Get(ctx, t, str(r, "pk"), str(r, "sk"))
	if str(old, "owner") != owner {
		return ErrConflict
	}
	r["status"] = "complete"
	return m.Put(ctx, t, r, false)
}
func setup(t *testing.T) (Service, *memoryStore, string) {
	t.Helper()
	m := &memoryStore{data: map[string]Record{}}
	s := Service{DB: m, Invoices: "nfe", Orders: "orders", Customers: "clients", Products: "products"}
	k := "TEST#2026#summer"
	m.data["products|COLLECTION#"+k+"|"] = Record{"entity_type": "collection", "collection_key": k, "name": "Verão", "brand_key": "TEST", "year": "2026"}
	return s, m, k
}
func example(t *testing.T, name string) []byte {
	t.Helper()
	p := filepath.Join("..", "..", "..", "..", "cadastrador", "NOTA-DANFE-PDF", "exemplo", "04122026", name)
	b, e := os.ReadFile(p)
	if os.IsNotExist(e) {
		t.Skip("arquivo privado de exemplo não está no checkout")
	}
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func fileRequest(b []byte, k, id string) ImportRequest {
	return ImportRequest{Content: base64.StdEncoding.EncodeToString(b), Filename: "test", CollectionKey: k, OrderID: id}
}

func TestActualFiles(t *testing.T) {
	x, e := ParseXML(example(t, "42261182663337000143550010015716971003143397-procNFe.xml"))
	if e != nil {
		t.Fatal(e)
	}
	if len(x.Items) != 48 {
		t.Fatal(len(x.Items))
	}
	found := false
	for _, i := range x.Items {
		if str(i, "cEAN") == "7900333550780" {
			found = true
			if str(i, "cProd") != "1404.47107.P.000106" {
				t.Fatal(i)
			}
		}
	}
	if !found {
		t.Fatal("EAN absent")
	}
	p, e := ParseCSV(example(t, "PedidoMarina.csv"))
	if e != nil {
		t.Fatal(e)
	}
	if p.TotalRows != 303 || len(p.Rows) != 303 || len(p.Clients) != 58 || p.RepeatedRows != 5 || len(p.Errors) != 0 {
		t.Fatalf("rows=%d clients=%d repeated=%d errors=%v", len(p.Rows), len(p.Clients), p.RepeatedRows, p.Errors)
	}
	zeroPrices, uniqueSizes := 0, 0
	for _, row := range p.Rows {
		if row.Value == "0" && row.ValueCents == 0 {
			zeroPrices++
		}
		if row.Size == "U" {
			uniqueSizes++
		}
	}
	// Six rows already use U; the missing size on line 284 becomes the seventh.
	if zeroPrices != 8 || uniqueSizes != 7 {
		t.Fatalf("zero prices=%d unique sizes=%d", zeroPrices, uniqueSizes)
	}
	for _, row := range p.Rows {
		if row.Line == 284 && row.Size != "U" {
			t.Fatalf("missing size became %q", row.Size)
		}
	}
}

func TestMissingCSVSizeAndPriceDefaultsPersist(t *testing.T) {
	ctx := context.Background()
	s, _, k := setup(t)
	o, e := s.CreateOrder(ctx, "Pedido tamanho único", k, "admin")
	if e != nil {
		t.Fatal(e)
	}
	for _, size := range []string{"", " ", "0", "00", "0.00", "0,0", "null", " NULL ", "nulo", "None", "x", "X", "u", "U"} {
		if normalizedSize(size) != "U" {
			t.Fatalf("size %q did not become U", size)
		}
		if variant("47107", size, "106") != variant("47107", "U", "000106") {
			t.Fatalf("variant mismatch for size %q", size)
		}
	}
	for _, price := range []string{"", " ", "null", " NULL ", "nulo", "None"} {
		if cents, e := money(price); e != nil || cents != 0 {
			t.Fatalf("price %q: %d %v", price, cents, e)
		}
	}
	for _, size := range []string{"p", "G", "10", "01"} {
		if normalizedSize(size) != normalized(size) {
			t.Fatalf("valid size changed: %q", size)
		}
	}
	b := []byte("CÓD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE\n47107;106;;;Maria\n47107;106;0;null;Maria\n47107;106;null; ;Maria\n47107;106;p;23,90;Maria\n")
	req := fileRequest(b, k, str(o, "id"))
	req.DryRun = true
	result, e := s.ImportCSV(ctx, req, "admin")
	if e != nil {
		t.Fatal(e)
	}
	p := result["preview"].(CSVPreview)
	if len(p.Rows) != 4 || len(p.Errors) != 0 || p.RepeatedRows != 2 {
		t.Fatalf("%+v", p)
	}
	for _, r := range p.Rows[:3] {
		if r.Size != "U" || r.Value != "0" || r.ValueCents != 0 {
			t.Fatalf("%+v", r)
		}
	}
	req.DryRun = false
	if _, e = s.ImportCSV(ctx, req, "admin"); e != nil {
		t.Fatal(e)
	}
	d, e := s.Detail(ctx, "orders-manual", str(o, "id"), nil, 100)
	if e != nil {
		t.Fatal(e)
	}
	zero := 0
	for _, r := range d["items"].([]Record) {
		if str(r, "size") == "U" {
			if r["value_cents"] != int64(0) || str(r, "value") != "0" {
				t.Fatal(r)
			}
			zero++
		}
	}
	if zero != 3 {
		t.Fatalf("expected 3 unique-size zero-price rows, got %d", zero)
	}
}
func TestCSVNormalizationAndMoney(t *testing.T) {
	b := []byte("CÓD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE;\n47107;106;p;23,90;  Maria   Silva ;ok\n47107;106;P;23,9;MARIA SILVA;\n")
	p, e := ParseCSV(b)
	if e != nil || len(p.Errors) > 0 {
		t.Fatal(e, p.Errors)
	}
	if len(p.Clients) != 1 || p.Rows[0].Client != "MARIA SILVA" || p.Rows[0].Size != "P" || p.Rows[0].ValueCents != 2390 || p.RepeatedRows != 1 || p.Rows[0].Notes != "ok" {
		t.Fatalf("%+v", p)
	}
	if variant("47107", "p", "106") != variant("47107", "P", "000106") {
		t.Fatal("numeric color mismatch")
	}
	if variant("1", "P", "AB01") == variant("1", "P", "AB1") {
		t.Fatal("alphanumeric color changed")
	}
	for _, v := range []string{"NaN", "1.234", "-1,00", "1,234", "1e3"} {
		if _, e := money(v); e == nil {
			t.Fatal("invalid currency accepted", v)
		}
	}
}
func TestImportLifecycleAndRetry(t *testing.T) {
	ctx := context.Background()
	s, m, k := setup(t)
	o, e := s.CreateOrder(ctx, "Pedido", k, "admin")
	if e != nil {
		t.Fatal(e)
	}
	b := []byte("CÓD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE\n47107;106;p;39,90;Maria Silva\n47107;106;p;39,90;Maria Silva\n")
	req := fileRequest(b, k, str(o, "id"))
	req.DryRun = true
	before := len(m.data)
	preview, e := s.ImportCSV(ctx, req, "admin")
	if e != nil {
		t.Fatal(e)
	}
	if len(m.data) != before || preview["preview"].(CSVPreview).RepeatedRows != 1 {
		t.Fatal("preview wrote data")
	}
	req.DryRun = false
	m.failAfter = m.writes + 3
	if _, e = s.ImportCSV(ctx, req, "admin"); e == nil {
		t.Fatal("expected injected failure")
	}
	d, e := s.Detail(ctx, "orders-manual", str(o, "id"), map[string]string{}, 100)
	if e != nil {
		t.Fatal(e)
	}
	if len(d["items"].([]Record)) != 0 {
		t.Fatal("partial import published")
	}
	m.failAfter = 0
	m.retry = true
	// A failed cleanup keeps its lease until expiry, as does the import lease.
	for _, r := range m.data {
		if r["import_lease_until"] != nil {
			r["import_lease_until"] = int64(0)
		}
	}
	result, e := s.ImportCSV(ctx, req, "admin")
	if e != nil {
		t.Fatal(e)
	}
	if result["row_count"] != 2 {
		t.Fatal(result)
	}
	d, e = s.Detail(ctx, "orders-manual", str(o, "id"), map[string]string{}, 100)
	if e != nil {
		t.Fatal(e)
	}
	lines := d["items"].([]Record)
	if len(lines) != 2 {
		t.Fatal(len(lines))
	}
	cid := str(lines[0], "client_id")
	c, _ := s.Detail(ctx, "customers-manual", cid, nil, 50)
	if str(c, "status") != "draft" {
		t.Fatal(c)
	}
	_, e = s.SaveCustomer(ctx, cid, Record{"phone": "31999999999", "neighborhood": "CENTRO"}, "admin")
	if e != nil {
		t.Fatal(e)
	}
	writes := m.writes
	result, e = s.ImportCSV(ctx, req, "admin")
	if e != nil || result["already_imported"] != true || m.writes != writes {
		t.Fatal("repeat not idempotent", result, e)
	}
	_, e = s.SaveCustomer(ctx, cid, Record{"status": "complete"}, "admin")
	if e == nil {
		t.Fatal("incomplete customer completed")
	}
	req.ImportNonce = "intentional"
	if _, e = s.ImportCSV(ctx, req, "admin"); e == nil {
		t.Fatal("existing client must be resolved")
	}
	req.ClientResolutions = map[string]string{"MARIA SILVA": cid}
	if _, e = s.ImportCSV(ctx, req, "admin"); e != nil {
		t.Fatal(e)
	}
	orders, e := s.ClientOrders(ctx, cid, nil, 100)
	if e != nil || len(orders["items"].([]Record)) != 4 {
		t.Fatal(orders, e)
	}
}
func TestEANJoinIndependentImportOrder(t *testing.T) {
	for _, xmlFirst := range []bool{true, false} {
		t.Run(fmt.Sprint(xmlFirst), func(t *testing.T) {
			ctx := context.Background()
			s, _, k := setup(t)
			o, _ := s.CreateOrder(ctx, "Pedido", k, "admin")
			id := str(o, "id")
			xreq := fileRequest(example(t, "42261182663337000143550010015716971003143397-procNFe.xml"), k, id)
			creq := fileRequest([]byte("CÓD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE\n47107;106;p;39,90;Maria\n47107;106;p;39,90;Joana\n"), k, id)
			xmlImport := func() {
				if _, e := s.ImportXML(ctx, xreq, "admin"); e != nil {
					t.Fatal(e)
				}
			}
			csvImport := func() {
				if _, e := s.ImportCSV(ctx, creq, "admin"); e != nil {
					t.Fatal(e)
				}
			}
			if xmlFirst {
				xmlImport()
				csvImport()
			} else {
				csvImport()
				xmlImport()
			}
			result, e := s.LookupEAN(ctx, "7900333550780", map[string]string{"order_id": id})
			if e != nil {
				t.Fatal(e)
			}
			if len(result["clients"].([]Record)) != 2 {
				t.Fatal(result)
			}
			if _, e = s.ImportXML(ctx, xreq, "admin"); e != nil {
				t.Fatal(e)
			}
			xreq.CollectionKey = "other"
			if _, e = s.ImportXML(ctx, xreq, "admin"); e == nil {
				t.Fatal("cross collection accepted")
			}
		})
	}
}
func TestRejectInvalidInputsAndRoutes(t *testing.T) {
	for _, xml := range []string{`<!DOCTYPE x><x/>`, `<root/>`, `<NFe xmlns="http://www.portalfiscal.inf.br/nfe"><infNFe Id="x"/></NFe>`} {
		if _, e := ParseXML([]byte(xml)); e == nil {
			t.Fatal("bad XML accepted")
		}
	}
	s, _, _ := setup(t)
	r := Serve(context.Background(), s, events.APIGatewayProxyRequest{HTTPMethod: "GET", Path: "/orders-manual", QueryStringParameters: map[string]string{"limit": "900"}}, "admin")
	if r.StatusCode != 400 {
		t.Fatal(r)
	}
	if Handle, _ := HandleRequest(context.Background(), events.APIGatewayProxyRequest{HTTPMethod: "OPTIONS"}); Handle.StatusCode != 200 {
		t.Fatal(Handle)
	}
	if r := Serve(context.Background(), s, events.APIGatewayProxyRequest{HTTPMethod: "GET", Path: "/danfe/fields"}, "admin"); r.StatusCode != 200 {
		t.Fatal(r)
	} else {
		var b map[string]interface{}
		if json.Unmarshal([]byte(r.Body), &b) != nil {
			t.Fatal("bad JSON")
		}
	}
}

type memoryDocuments map[string][]byte

func (d memoryDocuments) Put(_ context.Context, k string, b []byte, _ string) error {
	d[k] = b
	return nil
}
func (d memoryDocuments) URL(k string) (string, error) {
	if d[k] == nil {
		return "", fmt.Errorf("missing document")
	}
	return "https://example.invalid/private-download", nil
}
func TestPrivateDocumentsAndPDF(t *testing.T) {
	ctx := context.Background()
	s, _, k := setup(t)
	docs := memoryDocuments{}
	s.Documents = docs
	xreq := fileRequest(example(t, "42261182663337000143550010015716971003143397-procNFe.xml"), k, "")
	r, e := s.ImportXML(ctx, xreq, "admin")
	if e != nil {
		t.Fatal(e)
	}
	key := str(r, "key")
	if _, e = s.DocumentURL(ctx, key, "xml"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.DocumentURL(ctx, key, "pdf"); e == nil {
		t.Fatal("PDF should not exist")
	}
	if _, e = s.AttachPDF(ctx, key, fileRequest([]byte("invalid"), k, ""), "admin"); e == nil {
		t.Fatal("non-PDF accepted")
	}
	if _, e = s.AttachPDF(ctx, key, fileRequest([]byte("%PDF-1.7\ntest"), k, ""), "admin"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.DocumentURL(ctx, key, "pdf"); e != nil {
		t.Fatal(e)
	}
}
func TestAuthRejectsMissingOrInvalidToken(t *testing.T) {
	t.Setenv("JWT_SECRET", strings.Repeat("x", 32))
	for _, header := range []string{"", "Basic value", "Bearer invalid"} {
		r, e := HandleRequest(context.Background(), events.APIGatewayProxyRequest{HTTPMethod: "GET", Path: "/orders-manual", Headers: map[string]string{"Authorization": header}})
		if e != nil || r.StatusCode != 401 {
			t.Fatal(r, e)
		}
	}
}
