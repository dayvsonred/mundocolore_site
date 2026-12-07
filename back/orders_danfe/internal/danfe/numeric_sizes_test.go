package danfe

import (
	"context"
	"strings"
	"testing"
)

func TestNumericSizeKeysPreserveOriginalSizes(t *testing.T) {
	for _, size := range []string{"1", "01", "001"} {
		if variant("47347", size, "156114") != "47347#1#156114" {
			t.Fatalf("unmatched size %q", size)
		}
	}
	if normalizedSize("01") != "01" {
		t.Fatal("display size was changed")
	}
	if sizeKey("10") == sizeKey("1") || sizeKey("01A") == sizeKey("1") || sizeKey("P") != "P" || sizeKey("0") != "U" {
		t.Fatal("unrelated sizes were conflated")
	}
	if productIdentity("1203.47347.01.156114") != productIdentity("1203.47347.1.156114") {
		t.Fatal("numeric padding changed identity")
	}
	if productIdentity("1203.47347.01.00106") == productIdentity("1203.47347.1.106") {
		t.Fatal("color ambiguity protection was removed")
	}
}

func TestYasminiEANMatchesCSVSizeOneAndMultipleInvoices(t *testing.T) {
	ctx := context.Background()
	s, _, collection := setup(t)
	o, e := s.CreateOrder(ctx, "Pedido Marina", collection, "admin")
	if e != nil {
		t.Fatal(e)
	}
	oid := str(o, "id")
	csv := []byte("CÓD ROUPA;COD COR;TAMANHO;VALOR;CLIENTE\n47347;156114;1;109,9;YASMINI\n47347;156114;2;109,9;NARGY\n")
	if _, e = s.ImportCSV(ctx, fileRequest(csv, collection, oid), "admin"); e != nil {
		t.Fatal(e)
	}
	xml := example(t, "42261182663337000143550010015716971003143397-procNFe.xml")
	if _, e = s.ImportXML(ctx, fileRequest(xml, collection, oid), "admin"); e != nil {
		t.Fatal(e)
	}
	assertMatch := func() {
		t.Helper()
		r, err := s.LookupEAN(ctx, "7900333917484", nil)
		if err != nil {
			t.Fatal(err)
		}
		clients := r["clients"].([]Record)
		if len(clients) != 1 {
			t.Fatalf("expected Yasmini, got %+v", r)
		}
		client := clients[0]["client"].(Record)
		if str(client, "name") != "YASMINI" || len(clients[0]["items"].([]Record)) != 1 {
			t.Fatal(clients)
		}
	}
	assertMatch()
	// Another invoice may represent the same size without padding. It must not
	// turn the match into an ambiguity or duplicate the customer's ordered unit.
	second := strings.ReplaceAll(string(xml), "42261182663337000143550010015716971003143397", "42261182663337000143550010015716971003143398")
	second = strings.ReplaceAll(second, "1203.47347.01.156114", "1203.47347.1.156114")
	if _, e = s.ImportXML(ctx, fileRequest([]byte(second), collection, oid), "admin"); e != nil {
		t.Fatal(e)
	}
	assertMatch()
}
