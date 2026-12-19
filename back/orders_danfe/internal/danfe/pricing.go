package danfe

import (
	"context"
	"fmt"
	"math/big"
	"regexp"
	"sort"
	"strings"
)

var xmlPricePattern = regexp.MustCompile(`^[0-9]+(?:\.[0-9]{1,10})?$`)

// XML unit prices may have ten decimal places. Round half up to cents without
// passing money through float64, keeping the original fiscal value untouched.
func xmlCost(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, nil
	}
	if !xmlPricePattern.MatchString(value) {
		return 0, fmt.Errorf("vUnCom inválido: %s", value)
	}
	r, ok := new(big.Rat).SetString(value)
	if !ok {
		return 0, fmt.Errorf("vUnCom inválido")
	}
	r.Mul(r, big.NewRat(100, 1))
	n := roundPositive(r)
	if !n.IsInt64() || n.Int64() > 100000000000 {
		return 0, fmt.Errorf("vUnCom fora do limite")
	}
	return n.Int64(), nil
}

func roundPositive(r *big.Rat) *big.Int {
	n, remainder := new(big.Int), new(big.Int)
	n.QuoRem(r.Num(), r.Denom(), remainder)
	if remainder.Lsh(remainder, 1).Cmp(r.Denom()) >= 0 {
		n.Add(n, big.NewInt(1))
	}
	return n
}

func spreadBPS(value interface{}) (int64, error) {
	if value == nil {
		return 0, nil
	}
	r, ok := new(big.Rat).SetString(fmt.Sprint(value))
	if !ok || r.Sign() < 0 || r.Cmp(big.NewRat(10000, 1)) > 0 {
		return 0, fmt.Errorf("spread deve estar entre 0 e 10000%%")
	}
	r.Mul(r, big.NewRat(100, 1))
	if !r.IsInt() {
		return 0, fmt.Errorf("spread deve ter no máximo duas casas decimais")
	}
	return r.Num().Int64(), nil
}

func cents(r Record, key string) int64 {
	v, _ := new(big.Rat).SetString(fmt.Sprint(r[key]))
	if v == nil || !v.IsInt() || !v.Num().IsInt64() {
		return 0
	}
	return v.Num().Int64()
}

func priceFields(cost, spread int64, source string) Record {
	// The validated cost and spread bounds keep the multiplication inside int64.
	sale := (cost*(10000+spread) + 5000) / 10000
	return Record{"cost_price_cents": cost, "sale_price_cents": sale,
		"spread_percent": float64(spread) / 100, "price_source": source}
}

// Resolve again when reading: XML can arrive after CSV, and a single invoice's
// spread can change without rewriting ordered units or their printing state.
type pricing struct {
	s           Service
	ctx         context.Context
	collections map[string]Record
	invoices    map[string]Record
	links       map[string][]Record
}

func (s Service) prices(ctx context.Context) *pricing {
	return &pricing{s: s, ctx: ctx, collections: map[string]Record{}, invoices: map[string]Record{}, links: map[string][]Record{}}
}

func (p *pricing) collectionSpread(key string) (int64, error) {
	c, ok := p.collections[key]
	if !ok {
		var err error
		c, err = p.s.collection(p.ctx, key)
		if err != nil {
			return 0, err
		}
		p.collections[key] = c
	}
	return spreadBPS(c["spread_default_percent"])
}

func (p *pricing) invoiceHeader(key string) (Record, error) {
	h, ok := p.invoices[key]
	if !ok {
		var err error
		h, err = p.s.DB.Get(p.ctx, p.s.Invoices, "NFE#"+key, "META")
		if err != nil {
			return nil, err
		}
		if h == nil || str(h, "status") != "complete" {
			return nil, ErrConflict
		}
		p.invoices[key] = h
	}
	return h, nil
}

func (p *pricing) invoiceFields(item, header Record) (Record, error) {
	cost, err := xmlCost(str(item, "vUnCom"))
	if err != nil {
		return nil, err
	}
	spread, err := p.invoiceSpread(header)
	if err != nil {
		return nil, err
	}
	source := "danfe_xml"
	if strings.TrimSpace(str(item, "vUnCom")) == "" {
		source = "none"
	}
	return priceFields(cost, spread, source), nil
}

func (p *pricing) invoiceSpread(header Record) (int64, error) {
	if value, ok := header["spread_percent"]; ok {
		return spreadBPS(value)
	}
	return p.collectionSpread(str(header, "collection_key"))
}

func (p *pricing) manual(item Record) (Record, error) {
	v, err := p.manualBase(item)
	if err != nil {
		return nil, err
	}
	v["system_cost_price_cents"] = v["cost_price_cents"]
	_, manualCost := item["conference_cost_override_cents"]
	_, manualSale := item["conference_sale_override_cents"]
	v["manual_cost"], v["manual_sale"] = manualCost, manualSale
	if manualCost {
		cost := cents(item, "conference_cost_override_cents")
		v["cost_price_cents"], v["price_source"] = cost, "manual"
		if item["use_csv_price"] != true {
			spread, e := spreadBPS(v["spread_percent"])
			if e != nil {
				return nil, e
			}
			v["sale_price_cents"] = priceFields(cost, spread, "manual")["sale_price_cents"]
			v["sale_base_cents"], v["sale_base_source"] = cost, "manual"
		}
	}
	v["system_sale_price_cents"] = v["sale_price_cents"]
	if manualSale {
		v["sale_price_cents"] = cents(item, "conference_sale_override_cents")
	}
	return v, nil
}

func (p *pricing) manualBase(item Record) (Record, error) {
	key := str(item, "collection_key") + "#" + str(item, "order_id") + "#" + variant(str(item, "code"), str(item, "size"), str(item, "color"))
	linked, ok := p.links[key]
	if !ok {
		var err error
		linked, err = p.s.invoiceMatches(p.ctx, item)
		if err != nil {
			return nil, err
		}
		p.links[key] = linked
	}
	v := public(item)
	delete(v, "price_invoice_key")
	cost, source := cents(item, "value_cents"), "csv"
	if cost == 0 {
		source = "none"
	}
	// Prefer invoices with an actual XML cost, then this order's invoices over
	// collection-wide invoices. Within that scope use the newest deterministically.
	type candidate struct{ item, header Record }
	available := []candidate{}
	enriched := []Record{}
	for _, invoice := range linked {
		h, e := p.invoiceHeader(str(invoice, "invoice_key"))
		if e != nil {
			return nil, e
		}
		fields, e := p.invoiceFields(invoice, h)
		if e != nil {
			return nil, e
		}
		enriched = append(enriched, merge(public(invoice), fields))
		available = append(available, candidate{invoice, h})
	}
	v["invoices"] = enriched
	if str(item, "source") == "manual_entry" && str(item, "price_mode") == "manual" {
		spread, err := spreadBPS(item["manual_spread_percent"])
		if err != nil {
			return nil, err
		}
		cost := cents(item, "manual_cost_price_cents")
		merge(v, priceFields(cost, spread, "manual"))
		v["bipado"] = item["bipado"] == true
		v["use_csv_price"] = item["use_csv_price"] == true
		v["sale_base_cents"], v["sale_base_source"] = cost, "manual"
		if item["use_csv_price"] == true {
			base := cents(item, "value_cents")
			v["sale_price_cents"] = priceFields(base, spread, "csv")["sale_price_cents"]
			v["sale_base_cents"], v["sale_base_source"] = base, "csv"
		}
		return v, nil
	}
	sort.Slice(available, func(i, j int) bool {
		ac, bc := strings.TrimSpace(str(available[i].item, "vUnCom")) != "", strings.TrimSpace(str(available[j].item, "vUnCom")) != ""
		if ac != bc {
			return ac
		}
		a, b := available[i].header, available[j].header
		as, bs := str(a, "order_id") != "", str(b, "order_id") != ""
		if as != bs {
			return as
		}
		return str(a, "created_at")+str(a, "key")+str(available[i].item, "nItem") > str(b, "created_at")+str(b, "key")+str(available[j].item, "nItem")
	})
	if len(available) > 0 {
		chosen := available[0]
		fields, e := p.invoiceFields(chosen.item, chosen.header)
		if e != nil {
			return nil, e
		}
		if strings.TrimSpace(str(chosen.item, "vUnCom")) == "" {
			spread, err := p.invoiceSpread(chosen.header)
			if err != nil {
				return nil, err
			}
			fields = priceFields(cost, spread, source)
		}
		merge(v, fields)
		v["price_invoice_key"] = str(chosen.item, "invoice_key")
	} else {
		spread, err := p.collectionSpread(str(item, "collection_key"))
		if err != nil {
			return nil, err
		}
		merge(v, priceFields(cost, spread, source))
	}
	v["bipado"] = item["bipado"] == true
	v["use_csv_price"] = item["use_csv_price"] == true
	v["sale_base_cents"], v["sale_base_source"] = v["cost_price_cents"], v["price_source"]
	if item["use_csv_price"] == true {
		spread, err := spreadBPS(v["spread_percent"])
		if err != nil {
			return nil, err
		}
		base := cents(item, "value_cents")
		v["sale_price_cents"] = priceFields(base, spread, "csv")["sale_price_cents"]
		v["sale_base_cents"], v["sale_base_source"] = base, "csv"
	}
	return v, nil
}

// Only the invoice metadata changes. Every linked item uses this spread on its
// next read, including existing orders and future CSV imports.
func (s Service) UpdateInvoiceSpread(ctx context.Context, key string, percent *float64, user string) (Record, error) {
	h, err := s.prices(ctx).invoiceHeader(key)
	if err != nil {
		return nil, err
	}
	var spread int64
	if percent == nil {
		spread, err = s.prices(ctx).collectionSpread(str(h, "collection_key"))
	} else {
		spread, err = spreadBPS(*percent)
	}
	if err != nil {
		return nil, err
	}
	oldRevision := revision(h)
	h["spread_percent"] = float64(spread) / 100
	h["spread_updated_at"], h["spread_updated_by"] = now(), user
	h["revision"] = oldRevision + 1
	if err = s.DB.Atomic(ctx, []Change{{Table: s.Invoices, Item: h, Revision: oldRevision}}); err != nil {
		return nil, err
	}
	return public(h), nil
}
