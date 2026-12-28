package danfe

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"strconv"
	"strings"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/aws/aws-sdk-go/service/s3"
	"github.com/golang-jwt/jwt/v5"
)

func env(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
func response(status int, v interface{}) events.APIGatewayProxyResponse {
	b, _ := json.Marshal(v)
	return events.APIGatewayProxyResponse{StatusCode: status, Body: string(b), Headers: map[string]string{"Content-Type": "application/json; charset=utf-8", "Access-Control-Allow-Origin": "*", "Access-Control-Allow-Headers": "Content-Type,Authorization", "Access-Control-Allow-Methods": "GET,POST,PATCH,OPTIONS", "Cache-Control": "no-store"}}
}
func HandleRequest(ctx context.Context, req events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error) {
	if req.HTTPMethod == "OPTIONS" {
		return response(200, Record{}), nil
	}
	publicPath := strings.TrimPrefix(strings.Trim(req.Path, "/"), "prod/")
	if req.HTTPMethod == "POST" && publicPath == "public-customer-registrations" {
		sess, err := session.NewSession(&aws.Config{Region: aws.String(env("AWS_REGION", "sa-east-1"))})
		if err != nil {
			return response(503, Record{"message": "cadastro indisponível"}), nil
		}
		s := Service{DB: DynamoStore{DB: dynamodb.New(sess)}, Customers: env("MANUAL_CUSTOMERS_TABLE_NAME", "mundocolore-customers-manual")}
		return Serve(ctx, s, req, ""), nil
	}
	if req.HTTPMethod == "GET" && len(strings.Split(publicPath, "/")) == 2 && strings.HasPrefix(publicPath, "public-orders/") {
		sess, e := session.NewSession(&aws.Config{Region: aws.String(env("AWS_REGION", "sa-east-1"))})
		if e != nil {
			return response(503, Record{"message": "consulta indisponível"}), nil
		}
		s := Service{DB: DynamoStore{DB: dynamodb.New(sess)}, Logs: env("LOG_TABLE_NAME", "mundocolore-log"), Orders: env("MANUAL_ORDERS_TABLE_NAME", "mundocolore-orders-manual")}
		return Serve(ctx, s, req, ""), nil
	}
	secret := os.Getenv("JWT_SECRET")
	if len(secret) < 32 {
		return response(500, Record{"message": "autenticação não configurada"}), nil
	}
	auth := ""
	for k, v := range req.Headers {
		if strings.EqualFold(k, "Authorization") {
			auth = v
		}
	}
	parts := strings.Fields(auth)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return response(401, Record{"message": "faça login novamente"}), nil
	}
	token, e := jwt.Parse(parts[1], func(t *jwt.Token) (interface{}, error) { return []byte(secret), nil }, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
	if e != nil || !token.Valid {
		return response(401, Record{"message": "token inválido ou expirado"}), nil
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return response(401, Record{"message": "token inválido"}), nil
	}
	user, _ := claims["user_id"].(string)
	if user == "" {
		user, _ = claims["sub"].(string)
	}
	if user == "" {
		return response(401, Record{"message": "token sem usuário"}), nil
	}
	sess, e := session.NewSession(&aws.Config{Region: aws.String(env("AWS_REGION", "sa-east-1"))})
	if e != nil {
		log.Print(e)
		return response(500, Record{"message": "falha de configuração"}), nil
	}
	db := DynamoStore{DB: dynamodb.New(sess)}
	role, e := db.Get(ctx, env("ROLE_TABLE_NAME", "mundocolore-role"), user, "")
	if e != nil {
		log.Print("role lookup: ", e)
		return response(500, Record{"message": "falha ao verificar acesso"}), nil
	}
	if role == nil || role["active"] != true || str(role, "deactivated_at") != "" {
		return response(403, Record{"message": "acesso restrito ao administrador"}), nil
	}
	s := Service{DB: db, Invoices: env("DANFE_TABLE_NAME", "mundocolore-danfe"), Orders: env("MANUAL_ORDERS_TABLE_NAME", "mundocolore-orders-manual"), Customers: env("MANUAL_CUSTOMERS_TABLE_NAME", "mundocolore-customers-manual"), Products: env("PRODUCTS_TABLE_NAME", "mundocolore-products")}
	s.Logs = env("LOG_TABLE_NAME", "mundocolore-log")
	s.SiteURL = env("SITE_URL", "https://mundocolorestore.com")
	if bucket := os.Getenv("DOCUMENTS_BUCKET"); bucket != "" {
		s.Documents = S3Documents{Client: s3.New(sess), Bucket: bucket}
	}
	return Serve(ctx, s, req, user), nil
}

func Serve(ctx context.Context, s Service, req events.APIGatewayProxyRequest, user string) events.APIGatewayProxyResponse {
	path := strings.Trim(req.Path, "/")
	p := strings.Split(path, "/")
	if len(p) > 0 && p[0] == "prod" {
		p = p[1:]
	}
	if len(p) == 0 {
		return response(404, Record{"message": "rota não encontrada"})
	}
	q := req.QueryStringParameters
	if q == nil {
		q = map[string]string{}
	}
	limit := 50
	if q["limit"] != "" {
		n, e := strconv.Atoi(q["limit"])
		if e != nil || n < 1 || n > 100 {
			return response(400, Record{"message": "limit deve estar entre 1 e 100"})
		}
		limit = n
	}
	body := []byte(req.Body)
	if req.IsBase64Encoded {
		var e error
		body, e = base64.StdEncoding.DecodeString(req.Body)
		if e != nil {
			return response(400, Record{"message": "corpo inválido"})
		}
	}
	if len(body) > 3*1024*1024 {
		return response(413, Record{"message": "arquivo excede o limite"})
	}
	if p[0] == "printing" || p[0] == "public-orders" {
		return printingRoute(ctx, s, req, p, q, body, user, limit)
	}
	if p[0] == "public-customer-registrations" || p[0] == "external-registrations" {
		return externalRegistrationRoute(ctx, s, req, p, q, body, user, limit)
	}
	if (p[0] == "orders-manual" && len(p) >= 3 && (p[1] == "billing" || p[2] == "billing-records" || p[2] == "billing-actions")) ||
		(p[0] == "customers-manual" && len(p) == 3 && p[2] == "whatsapp-contacts") {
		return billingRoute(ctx, s, req, p, q, body, user, limit)
	}
	var result Record
	var err error
	matched := false
	if req.HTTPMethod == "POST" && len(p) == 2 && p[0] == "customers-manual" && p[1] == "merge" {
		var input MergeCustomersRequest
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.DisallowUnknownFields()
		if len(body) > 32000 || decoder.Decode(&input) != nil || decoder.Decode(new(interface{})) != io.EOF {
			return response(400, Record{"message": "JSON inválido ou campos não permitidos"})
		}
		result, err = s.MergeCustomers(ctx, input, user)
		matched = true
	}
	if len(p) == 3 && p[0] == "customers-manual" && p[1] == "merge" && (req.HTTPMethod == "GET" || req.HTTPMethod == "POST") {
		result, err = s.CustomerMerge(ctx, p[2], user, req.HTTPMethod == "POST")
		matched = true
	}
	if req.HTTPMethod == "POST" && len(p) == 5 && p[0] == "orders-manual" && p[2] == "clients" && p[4] == "items" {
		var input ManualItemCreateRequest
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.DisallowUnknownFields()
		if len(body) > 16000 || decoder.Decode(&input) != nil || decoder.Decode(new(interface{})) != io.EOF {
			return response(400, Record{"message": "JSON inválido ou campos não permitidos"})
		}
		result, err = s.AddManualItems(ctx, p[1], p[3], input, user)
		matched = true
	}
	if req.HTTPMethod == "POST" && len(p) == 5 && p[0] == "orders-manual" && p[2] == "clients" && p[4] == "document" {
		var input SelectedDocumentRequest
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || decoder.Decode(new(interface{})) != io.EOF {
			return response(400, Record{"message": "JSON inválido ou campos não permitidos"})
		}
		result, err = s.ClientSelectedOrderDocument(ctx, p[1], p[3], input)
		matched = true
	}
	if req.HTTPMethod == "GET" {
		switch {
		case len(p) == 3 && p[0] == "orders-manual" && p[2] == "conference":
			result, err = s.Conference(ctx, p[1], q, limit)
			matched = true
		case len(p) == 4 && p[0] == "orders-manual" && p[1] == "clients" && p[3] == "order-options":
			result, err = s.ClientOrderOptions(ctx, p[2])
			matched = true
		case len(p) == 3 && p[0] == "orders-manual" && p[2] == "installment-dates":
			result, err = s.OrderDates(ctx, p[1])
			matched = true
		case len(p) == 5 && p[0] == "orders-manual" && p[2] == "clients" && p[4] == "document":
			result, err = s.ClientOrderDocument(ctx, p[1], p[3], q)
			matched = true
		case len(p) == 3 && p[0] == "danfe" && p[2] == "document":
			result, err = s.DocumentURL(ctx, p[1], q["type"])
			matched = true
		case len(p) == 2 && p[0] == "danfe" && p[1] == "fields":
			result = Record{"version": "NFE-4.00", "fields": Dictionary()}
			matched = true
		case len(p) == 1 && (p[0] == "danfe" || p[0] == "orders-manual" || p[0] == "customers-manual"):
			result, err = s.List(ctx, p[0], q, limit)
			matched = true
		case len(p) == 4 && p[0] == "danfe" && p[1] == "ean" && p[3] == "orders":
			result, err = s.LookupEAN(ctx, p[2], q)
			matched = true
		case len(p) == 4 && p[0] == "orders-manual" && p[1] == "clients" && p[3] == "orders":
			result, err = s.ClientOrders(ctx, p[2], q, limit)
			matched = true
		case len(p) == 3 && p[0] == "orders-manual" && p[2] == "item-options":
			result, err = s.OrderItemOptions(ctx, p[1])
			matched = true
		case len(p) == 2 && (p[0] == "danfe" || p[0] == "orders-manual" || p[0] == "customers-manual"):
			result, err = s.Detail(ctx, p[0], p[1], q, limit)
			matched = true
		}
	}
	if req.HTTPMethod == "PATCH" && len(p) == 3 && p[0] == "orders-manual" && p[2] == "conference" {
		var input ConferenceSaveRequest
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.DisallowUnknownFields()
		if len(body) > 200000 || decoder.Decode(&input) != nil || decoder.Decode(new(interface{})) != io.EOF {
			return response(400, Record{"message": "JSON inválido ou campos não permitidos"})
		}
		result, err = s.SaveConference(ctx, p[1], input, user)
		matched = true
	}
	if len(p) == 3 && p[0] == "orders-manual" && p[2] == "installment-dates" && (req.HTTPMethod == "PATCH" || req.HTTPMethod == "POST") {
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.DisallowUnknownFields()
		if req.HTTPMethod == "PATCH" {
			var input OrderDatesRequest
			if decoder.Decode(&input) != nil || decoder.Decode(new(interface{})) != io.EOF {
				return response(400, Record{"message": "JSON inválido ou campos não permitidos"})
			}
			result, err = s.SaveOrderDates(ctx, p[1], input, user)
		} else {
			var input ApplyOrderDatesRequest
			if decoder.Decode(&input) != nil || decoder.Decode(new(interface{})) != io.EOF {
				return response(400, Record{"message": "JSON inválido ou campos não permitidos"})
			}
			result, err = s.ApplyOrderDates(ctx, p[1], input, user)
		}
		matched = true
	}
	if req.HTTPMethod == "PATCH" && len(p) == 5 && p[0] == "orders-manual" && p[2] == "clients" && p[4] == "pricing" {
		var input ClientPricingRequest
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.DisallowUnknownFields()
		if len(body) > 32000 || decoder.Decode(&input) != nil || decoder.Decode(new(interface{})) != io.EOF {
			return response(400, Record{"message": "JSON inválido ou campos não permitidos"})
		}
		result, err = s.SaveClientPricing(ctx, p[1], p[3], input, user)
		matched = true
	}
	if req.HTTPMethod == "PATCH" && len(p) == 4 && p[0] == "orders-manual" && p[2] == "items" {
		var input ItemEditRequest
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.DisallowUnknownFields()
		if len(body) > 16000 || decoder.Decode(&input) != nil || decoder.Decode(new(interface{})) != io.EOF {
			return response(400, Record{"message": "JSON inválido ou campos não permitidos"})
		}
		result, err = s.EditOrderItem(ctx, p[1], p[3], input, user)
		matched = true
	}
	if req.HTTPMethod == "POST" && ((len(p) == 2 && p[0] == "danfe" && p[1] == "import-file") || (len(p) == 3 && p[0] == "orders-manual" && p[2] == "import-file")) {
		var input ImportRequest
		if json.Unmarshal(body, &input) != nil {
			return response(400, Record{"message": "JSON inválido"})
		}
		if p[0] == "danfe" {
			result, err = s.ImportXML(ctx, input, user)
		} else {
			input.OrderID = p[1]
			result, err = s.ImportCSV(ctx, input, user)
		}
		matched = true
	}
	if req.HTTPMethod == "POST" && len(p) == 3 && p[0] == "danfe" && p[2] == "pdf" {
		var input ImportRequest
		if json.Unmarshal(body, &input) != nil {
			return response(400, Record{"message": "JSON inválido"})
		}
		result, err = s.AttachPDF(ctx, p[1], input, user)
		matched = true
	}
	if req.HTTPMethod == "POST" && len(p) == 3 && p[0] == "danfe" && p[2] == "spread" {
		var input struct {
			SpreadPercent *float64 `json:"spread_percent"`
		}
		if json.Unmarshal(body, &input) != nil {
			return response(400, Record{"message": "JSON inválido"})
		}
		result, err = s.UpdateInvoiceSpread(ctx, p[1], input.SpreadPercent, user)
		matched = true
	}
	if req.HTTPMethod == "PATCH" && ((len(p) == 3 && p[0] == "danfe" && p[2] == "installments") || (len(p) == 5 && p[0] == "orders-manual" && p[2] == "clients" && p[4] == "receipt-settings")) {
		var input Record
		if json.Unmarshal(body, &input) != nil {
			return response(400, Record{"message": "JSON inválido"})
		}
		if p[0] == "danfe" {
			result, err = s.UpdateInvoiceInstallments(ctx, p[1], input, user)
		} else {
			result, err = s.SaveReceiptSettings(ctx, p[1], p[3], input, user)
		}
		matched = true
	}
	if req.HTTPMethod == "POST" && len(p) == 1 && p[0] == "orders-manual" {
		var input Record
		if json.Unmarshal(body, &input) != nil {
			return response(400, Record{"message": "JSON inválido"})
		}
		result, err = s.CreateOrder(ctx, str(input, "name"), str(input, "collection_key"), user)
		matched = true
	}
	if (req.HTTPMethod == "POST" && len(p) == 1 && p[0] == "customers-manual") || (req.HTTPMethod == "PATCH" && len(p) == 2 && p[0] == "customers-manual") {
		var input Record
		if json.Unmarshal(body, &input) != nil {
			return response(400, Record{"message": "JSON inválido"})
		}
		id := ""
		if len(p) == 2 {
			id = p[1]
		}
		result, err = s.SaveCustomer(ctx, id, input, user)
		matched = true
	}
	if !matched {
		return response(404, Record{"message": "rota não encontrada"})
	}
	if err != nil {
		if errors.Is(err, ErrConflict) {
			return response(409, Record{"message": err.Error()})
		}
		if _, ok := err.(interface{ Code() string }); ok {
			log.Print("DynamoDB: ", err)
			return response(500, Record{"message": "falha ao acessar os dados; tente novamente"})
		}
		return response(400, Record{"message": err.Error()})
	}
	return response(200, result)
}

// Dictionary is shared with the DynamoDB seed so descriptions stay consistent.
//
//go:embed fields.json
var dictionaryJSON []byte

func Dictionary() Record {
	var fields Record
	_ = json.Unmarshal(dictionaryJSON, &fields)
	return fields
}
