package danfe

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

func externalInput() ExternalRegistrationRequest {
	return ExternalRegistrationRequest{RequestID: "0123456789abcdef0123456789abcdef", Name: "Maria Silva", Phone: "(31) 99999-9999", Email: "maria@example.test", CPF: "529.982.247-25", PostalCode: "30110-000", Street: "Rua Nova", Number: "42", City: "Belo Horizonte", State: "mg"}
}
func TestExternalReferralValidationAndPersistence(t *testing.T) {
	for _, tc := range []struct {
		name, value, want string
		invalid           bool
	}{
		{name: "omitted"},
		{name: "blank", value: "   "},
		{name: "free text", value: "  João D’Ávila  ", want: "João D’Ávila"},
		{name: "accented limit", value: strings.Repeat("ã", 200), want: strings.Repeat("ã", 200)},
		{name: "too long", value: strings.Repeat("ã", 201), invalid: true},
		{name: "control character", value: "João\nSilva", invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, db, _ := setup(t)
			ctx := context.Background()
			in := externalInput()
			in.ReferralName = tc.value
			body, _ := json.Marshal(in)
			res := Serve(ctx, s, events.APIGatewayProxyRequest{HTTPMethod: "POST", Path: "/public-customer-registrations", Body: string(body)}, "")
			if tc.invalid {
				if res.StatusCode != 400 || db.writes != 0 {
					t.Fatalf("invalid referral accepted: %#v, writes %d", res, db.writes)
				}
				return
			}
			if res.StatusCode != 200 || strings.Contains(res.Body, "referral_name") {
				t.Fatalf("public response: %#v", res)
			}
			r, err := s.ExternalRegistration(ctx, in.RequestID)
			if err != nil || str(r, "referral_name") != tc.want {
				t.Fatalf("referral not preserved: %#v, %v", r, err)
			}
			if _, err = s.SubmitExternalRegistration(ctx, in); err != nil {
				t.Fatalf("retry failed: %v", err)
			}
		})
	}
}

func TestExternalReferralKeepsLegacyRetryHash(t *testing.T) {
	s, db, _ := setup(t)
	ctx := context.Background()
	in := externalInput()
	// This is the canonical payload stored before referrals were introduced.
	legacy := `{"city":"Belo Horizonte","complement":"","cpf":"52998224725","email":"maria@example.test","name":"Maria Silva","neighborhood":"","number":"42","phone":"31999999999","postal_code":"30110000","state":"MG","street":"Rua Nova"}`
	r := record("EXTERNAL#"+in.RequestID, "META", "external_registration")
	r["payload_hash"] = digest([]byte(legacy))
	if err := db.Put(ctx, s.Customers, r, true); err != nil {
		t.Fatal(err)
	}
	writes := db.writes
	if _, err := s.SubmitExternalRegistration(ctx, in); err != nil || db.writes != writes {
		t.Fatalf("legacy retry failed: %v", err)
	}
	in.ReferralName = "João"
	if _, err := s.SubmitExternalRegistration(ctx, in); err == nil {
		t.Fatal("changed referral accepted with an existing request ID")
	}
}

func TestExternalReferralLinkRequiresFieldApproval(t *testing.T) {
	for _, approve := range []bool{false, true} {
		s, db, _, target, _ := mergeFixture(t, 1)
		ctx := context.Background()
		in := externalInput()
		in.ReferralName = "João D’Ávila"
		if _, err := s.SubmitExternalRegistration(ctx, in); err != nil {
			t.Fatal(err)
		}
		c, _ := db.Get(ctx, s.Customers, "CLIENT#"+target, "META")
		c["referral_name"] = "Ana"
		if err := db.Put(ctx, s.Customers, c, false); err != nil {
			t.Fatal(err)
		}
		fields := []string{"phone"}
		want := "Ana"
		if approve {
			fields = append(fields, "referral_name")
			want = in.ReferralName
		}
		r, err := s.LinkExternalRegistration(ctx, in.RequestID, ExternalLinkRequest{ClientID: target, ExpectedRevision: 1, ExpectedCustomerRevision: revision(c), Fields: fields}, "admin")
		if err != nil || str(r, "referral_name") != in.ReferralName {
			t.Fatalf("referral lost from submission: %#v, %v", r, err)
		}
		c, _ = db.Get(ctx, s.Customers, "CLIENT#"+target, "META")
		if str(c, "referral_name") != want {
			t.Fatalf("approve=%v: got referral %q, want %q", approve, str(c, "referral_name"), want)
		}
	}
}

func TestCustomerReferralUpdates(t *testing.T) {
	s, db, _ := setup(t)
	ctx := context.Background()
	c, err := s.SaveCustomer(ctx, "", Record{"name": "Maria", "status": "draft", "referral_name": "  João  "}, "admin")
	if err != nil || str(c, "referral_name") != "João" {
		t.Fatalf("referral not saved: %#v, %v", c, err)
	}
	for _, value := range []string{strings.Repeat("ã", 201), "João\nSilva"} {
		if _, err := s.SaveCustomer(ctx, str(c, "id"), Record{"expected_revision": revision(c), "referral_name": value}, "admin"); err == nil {
			t.Fatal("invalid referral accepted by customer update")
		}
	}
	stored, _ := db.Get(ctx, s.Customers, "CLIENT#"+str(c, "id"), "META")
	if str(stored, "referral_name") != "João" {
		t.Fatal("failed updates changed stored referral")
	}
	c, err = s.SaveCustomer(ctx, str(c, "id"), Record{"expected_revision": revision(c), "referral_name": ""}, "admin")
	if err != nil || str(c, "referral_name") != "" {
		t.Fatalf("could not clear optional referral: %#v, %v", c, err)
	}
}

func TestExternalSubmissionIsIndependentPrivateAndIdempotent(t *testing.T) {
	s, db, _ := setup(t)
	ctx := context.Background()
	in := externalInput()
	receipt, err := s.SubmitExternalRegistration(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(receipt) != 2 || str(receipt, "id") != in.RequestID {
		t.Fatalf("public response: %#v", receipt)
	}
	before := db.writes
	if _, err = s.SubmitExternalRegistration(ctx, in); err != nil || db.writes != before {
		t.Fatalf("duplicate write: %v", err)
	}
	in.Name = "Outra pessoa"
	if _, err = s.SubmitExternalRegistration(ctx, in); err == nil {
		t.Fatal("reused request accepted different payload")
	}
	r, err := s.ExternalRegistration(ctx, in.RequestID)
	if err != nil {
		t.Fatal(err)
	}
	if str(r, "client_id") != "" || str(r, "status") != "pending" || str(r, "cpf") != "52998224725" || str(r, "phone") != "31999999999" || str(r, "state") != "MG" {
		t.Fatalf("bad submission: %#v", r)
	}
	clients, err := s.ListCustomers(ctx, nil, 100)
	if err != nil || len(records(clients["items"])) != 0 {
		t.Fatalf("submission leaked into customers: %#v, %v", clients, err)
	}
	if _, ok := externalSafe(r)["payload_hash"]; ok {
		t.Fatal("internal hash exposed")
	}
}
func TestExternalValidationAndStrictPublicEndpoint(t *testing.T) {
	s, _, _ := setup(t)
	ctx := context.Background()
	mutations := []func(*ExternalRegistrationRequest){
		func(r *ExternalRegistrationRequest) { r.Name = " " }, func(r *ExternalRegistrationRequest) { r.Phone = "123" },
		func(r *ExternalRegistrationRequest) { r.CPF = "11111111111" }, func(r *ExternalRegistrationRequest) { r.CPF = "52998224724" },
		func(r *ExternalRegistrationRequest) { r.PostalCode = "123" }, func(r *ExternalRegistrationRequest) { r.Email = "Maria <a@example.test>" },
		func(r *ExternalRegistrationRequest) { r.State = "ZZ" }, func(r *ExternalRegistrationRequest) { r.Street = "Rua\nOutra" },
		func(r *ExternalRegistrationRequest) { r.Website = "bot" }, func(r *ExternalRegistrationRequest) { r.RequestID = "bad" },
	}
	for i, mutate := range mutations {
		in := externalInput()
		mutate(&in)
		if _, err := s.SubmitExternalRegistration(ctx, in); err == nil {
			t.Fatalf("invalid case %d accepted", i)
		}
	}
	in := externalInput()
	in.CPF = ""
	in.PostalCode = ""
	in.Email = ""
	in.State = ""
	b, _ := json.Marshal(in)
	req := events.APIGatewayProxyRequest{HTTPMethod: "POST", Path: "/prod/public-customer-registrations", Body: base64.StdEncoding.EncodeToString(b), IsBase64Encoded: true}
	if res := Serve(ctx, s, req, ""); res.StatusCode != 200 || strings.Contains(res.Body, in.Name) || strings.Contains(res.Body, in.Phone) {
		t.Fatalf("public submit: %#v", res)
	}
	for _, body := range []string{`{"name":"X","client_id":"existing"}`, string(b) + ` {}`, strings.Repeat("x", 8200), `null`} {
		req.Body = body
		req.IsBase64Encoded = false
		if res := Serve(ctx, s, req, ""); res.StatusCode != 400 {
			t.Fatalf("unsafe body: %d", res.StatusCode)
		}
	}
	for _, path := range []string{"/external-registrations", "/external-registrations/" + in.RequestID, "/public-customer-registrations/extra"} {
		if res := Serve(ctx, s, events.APIGatewayProxyRequest{HTTPMethod: "GET", Path: path}, ""); res.StatusCode != 401 {
			t.Fatalf("unauthenticated read: %s %d", path, res.StatusCode)
		}
	}
	t.Setenv("JWT_SECRET", strings.Repeat("x", 32))
	for _, path := range []string{"/external-registrations", "/public-customer-registrations", "/public-customer-registrations/extra", "/customers-manual"} {
		res, err := HandleRequest(ctx, events.APIGatewayProxyRequest{HTTPMethod: "GET", Path: path})
		if err != nil || res.StatusCode != 401 {
			t.Fatalf("authentication bypass: %s %d %v", path, res.StatusCode, err)
		}
	}
}
func TestExternalLinkPreservesOrdersAndOnlyAppliesApprovedFields(t *testing.T) {
	s, db, _, target, source := mergeFixture(t, 1)
	ctx := context.Background()
	in := externalInput()
	if _, err := s.SubmitExternalRegistration(ctx, in); err != nil {
		t.Fatal(err)
	}
	c, _ := db.Get(ctx, s.Customers, "CLIENT#"+target, "META")
	c["phone"] = "31911111111"
	c["complement"] = "Casa"
	c["installments"] = 3
	c["installment_start_date"] = "2026-12-20"
	c["fixed_due_day"] = true
	if err := db.Put(ctx, s.Customers, c, false); err != nil {
		t.Fatal(err)
	}
	ordersBefore := map[string]Record{}
	for key, value := range db.data {
		if strings.HasPrefix(key, s.Orders+"|") {
			ordersBefore[key] = clone(value)
		}
	}
	before, _ := json.Marshal(ordersBefore)
	request := ExternalLinkRequest{ClientID: target, ExpectedRevision: 1, ExpectedCustomerRevision: revision(c), Fields: []string{"name", "cpf", "street", "number"}}
	linked, err := s.LinkExternalRegistration(ctx, in.RequestID, request, "admin-1")
	if err != nil {
		t.Fatal(err)
	}
	c, _ = db.Get(ctx, s.Customers, "CLIENT#"+target, "META")
	if str(c, "name") != "MARIA SILVA" || str(c, "cpf") != "52998224725" || str(c, "street") != "Rua Nova" || str(c, "phone") != "31911111111" || str(c, "complement") != "Casa" || cents(c, "installments") != 3 || str(c, "installment_start_date") != "2026-12-20" {
		t.Fatalf("wrong customer update: %#v", c)
	}
	if str(c, "g1sk") != "MARIA SILVA#"+target || str(c, "g2pk") != "NAME#MARIA SILVA" {
		t.Fatal("name indexes not updated")
	}
	ordersAfter := map[string]Record{}
	for key, value := range db.data {
		if strings.HasPrefix(key, s.Orders+"|") {
			ordersAfter[key] = clone(value)
		}
	}
	after, _ := json.Marshal(ordersAfter)
	if string(before) != string(after) {
		t.Fatal("link changed order records")
	}
	if str(linked, "linked_by") != "admin-1" || str(linked, "client_id") != target || str(linked, "status") != "linked" || str(linked, "phone") != "31999999999" {
		t.Fatalf("original submission not retained: %#v", linked)
	}
	writes := db.writes
	if _, err = s.LinkExternalRegistration(ctx, in.RequestID, request, "admin-1"); err != nil || db.writes != writes {
		t.Fatalf("link retry wrote again: %v", err)
	}
	otherChoice := request
	otherChoice.Fields = []string{"phone"}
	if _, err = s.LinkExternalRegistration(ctx, in.RequestID, otherChoice, "admin-2"); !errors.Is(err, ErrConflict) {
		t.Fatalf("different approved fields silently accepted: %v", err)
	}
	request.ClientID = source
	if _, err = s.LinkExternalRegistration(ctx, in.RequestID, request, "admin-2"); err == nil {
		t.Fatal("linked a second customer")
	}
	pending, _ := s.ListExternalRegistrations(ctx, map[string]string{"status": "pending"}, 100)
	if len(records(pending["items"])) != 0 {
		t.Fatal("linked submission remains pending")
	}
	all, _ := s.ListExternalRegistrations(ctx, map[string]string{"status": "linked"}, 100)
	if len(records(all["items"])) != 1 {
		t.Fatal("linked submission missing")
	}
}
func TestExternalLinkConflictAndFailureAreAtomic(t *testing.T) {
	for _, scenario := range []string{"stale-customer", "stale-submission", "storage-failure", "locked", "archived", "empty-field", "unknown-field", "repeated-field"} {
		t.Run(scenario, func(t *testing.T) {
			s, db, _, target, _ := mergeFixture(t, 1)
			ctx := context.Background()
			in := externalInput()
			if _, err := s.SubmitExternalRegistration(ctx, in); err != nil {
				t.Fatal(err)
			}
			c, _ := db.Get(ctx, s.Customers, "CLIENT#"+target, "META")
			req := ExternalLinkRequest{ClientID: target, ExpectedRevision: 1, ExpectedCustomerRevision: revision(c), Fields: []string{"street"}}
			switch scenario {
			case "stale-customer":
				req.ExpectedCustomerRevision++
			case "stale-submission":
				req.ExpectedRevision++
			case "storage-failure":
				db.failAfter = db.writes + 2
			case "locked":
				c["merge_operation_id"] = "busy"
				_ = db.Put(ctx, s.Customers, c, false)
			case "archived":
				c["merged_into"] = "another"
				_ = db.Put(ctx, s.Customers, c, false)
			case "empty-field":
				req.Fields = []string{"complement"}
			case "unknown-field":
				req.Fields = []string{"installments"}
			case "repeated-field":
				req.Fields = []string{"street", "street"}
			}
			_, err := s.LinkExternalRegistration(ctx, in.RequestID, req, "admin")
			if err == nil {
				t.Fatal("invalid link accepted")
			}
			if strings.HasPrefix(scenario, "stale") && !errors.Is(err, ErrConflict) {
				t.Fatalf("not a conflict: %v", err)
			}
			stored, _ := db.Get(ctx, s.Customers, "CLIENT#"+target, "META")
			r, _ := s.ExternalRegistration(ctx, in.RequestID)
			if str(stored, "street") != "" || str(r, "status") != "pending" {
				t.Fatal("partial update")
			}
		})
	}
}
func TestExternalFiltersPaginationAndCustomerCPF(t *testing.T) {
	s, db, _ := setup(t)
	ctx := context.Background()
	for i, id := range []string{strings.Repeat("a", 32), strings.Repeat("b", 32), strings.Repeat("c", 32)} {
		in := externalInput()
		in.RequestID = id
		if _, err := s.SubmitExternalRegistration(ctx, in); err != nil {
			t.Fatal(err)
		}
		r, _ := s.ExternalRegistration(ctx, id)
		r["created_at"] = []string{"2026-12-10T02:00:00Z", "2026-12-10T10:00:00Z", "2026-12-11T02:00:00Z"}[i]
		r["g1sk"] = str(r, "created_at") + id
		r["g2sk"] = str(r, "g1sk")
		_ = db.Put(ctx, s.Customers, r, false)
	}
	filters := map[string]string{"name": "maria", "phone": "(31)", "cpf": "529.982", "created_from": "2026-12-10", "created_to": "2026-12-10", "status": "pending"}
	first, err := s.ListExternalRegistrations(ctx, filters, 1)
	if err != nil || len(records(first["items"])) != 1 || str(first, "next_cursor") == "" {
		t.Fatalf("first page: %#v %v", first, err)
	}
	filters["cursor"] = str(first, "next_cursor")
	second, err := s.ListExternalRegistrations(ctx, filters, 1)
	if err != nil || len(records(second["items"])) != 1 {
		t.Fatalf("second page: %#v %v", second, err)
	}
	if str(records(first["items"])[0], "id") == str(records(second["items"])[0], "id") {
		t.Fatal("duplicate page")
	}
	filters["name"] = "ANA"
	if _, err = s.ListExternalRegistrations(ctx, filters, 1); err == nil {
		t.Fatal("cursor accepted changed filters")
	}
	for _, filter := range []map[string]string{{"status": "invalid"}, {"cpf": "abc"}, {"created_from": "2026-02-30"}, {"created_from": "2026-12-11", "created_to": "2026-12-10"}} {
		if _, err = s.ListExternalRegistrations(ctx, filter, 100); err == nil {
			t.Fatal("invalid filter accepted")
		}
	}
	c, err := s.SaveCustomer(ctx, "", Record{"name": "Maria", "cpf": "529.982.247-25"}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.ListCustomers(ctx, map[string]string{"cpf": "529.982"}, 100)
	if err != nil || len(records(list["items"])) != 1 {
		t.Fatalf("CPF search failed: %v", err)
	}
	if _, err = s.SaveCustomer(ctx, str(c, "id"), Record{"cpf": "11111111111"}, "admin"); err == nil {
		t.Fatal("invalid manual CPF accepted")
	}
}
