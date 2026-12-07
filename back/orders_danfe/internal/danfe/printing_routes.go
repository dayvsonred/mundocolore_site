package danfe

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/aws/aws-lambda-go/events"
	"log"
	"strings"
)

func printingRoute(ctx context.Context, s Service, req events.APIGatewayProxyRequest, p []string, q map[string]string, body []byte, user string, limit int) events.APIGatewayProxyResponse {
	var r Record
	var e error
	in := Record{}
	if req.HTTPMethod == "POST" || req.HTTPMethod == "PATCH" {
		if len(body) > 16000 || json.Unmarshal(body, &in) != nil {
			return response(400, Record{"message": "JSON inválido"})
		}
	}
	if p[0] == "public-orders" {
		if req.HTTPMethod != "GET" || len(p) != 2 {
			return response(404, Record{"message": "pedido indisponível"})
		}
		r, e = s.PublicOrder(ctx, p[1])
		if e != nil {
			return response(404, Record{"message": "pedido indisponível"})
		}
		return response(200, r)
	}
	if user == "" {
		return response(401, Record{"message": "faça login"})
	}
	switch {
	case req.HTTPMethod == "POST" && len(p) == 2 && p[1] == "verifications":
		r, e = s.PrintingLookup(ctx, in, user)
	case req.HTTPMethod == "POST" && len(p) == 4 && p[1] == "verifications" && p[3] == "selection":
		r, e = s.SelectPrinting(ctx, p[2], in, user)
	case req.HTTPMethod == "POST" && len(p) == 4 && p[1] == "verifications" && p[3] == "prints":
		r, e = s.PreparePrint(ctx, p[2], in, user)
	case req.HTTPMethod == "PATCH" && len(p) == 4 && p[1] == "verifications" && p[3] == "neighborhood":
		r, e = s.UpdatePrintingNeighborhood(ctx, p[2], in, user)
	case req.HTTPMethod == "PATCH" && len(p) == 4 && p[1] == "verifications" && p[3] == "installments":
		r, e = s.UpdatePrintingInstallments(ctx, p[2], in, user)
	case req.HTTPMethod == "POST" && len(p) == 4 && p[1] == "verifications" && p[3] == "receipts":
		r, e = s.CreateReceipt(ctx, p[2], in, user)
	case req.HTTPMethod == "PATCH" && len(p) == 3 && p[1] == "prints":
		r, e = s.FinishPrint(ctx, p[2], in, user)
	case req.HTTPMethod == "POST" && len(p) == 3 && p[1] == "items" && p[2] == "uncheck":
		r, e = s.UncheckItem(ctx, in, user)
	case req.HTTPMethod == "POST" && len(p) == 4 && p[1] == "verifications" && p[3] == "revoke":
		r, e = s.RevokePublic(ctx, p[2], user)
	case req.HTTPMethod == "GET" && len(p) == 2 && p[1] == "verifications":
		partition := "VERIFICATIONS"
		if q["type"] == "prints" {
			partition = "PRINTS"
		} else if q["type"] == "events" {
			partition = "EVENTS"
		}
		index, keyName := "g1", partition
		if q["day"] != "" {
			index, keyName = "g2", "DAY#"+q["day"]
		}
		rows, next, er := s.DB.Page(ctx, s.Logs, index, keyName, "", limit, q["cursor"])
		e = er
		items := []Record{}
		for _, row := range rows {
			if str(row, "g1pk") != partition {
				continue
			}
			if q["day"] != "" && str(row, "server_day") != q["day"] {
				continue
			}
			if q["ean"] != "" && str(row, "ean") != q["ean"] {
				continue
			}
			if q["status"] != "" && str(row, "status") != q["status"] {
				continue
			}
			search, _ := json.Marshal(row["candidates"])
			if q["q"] != "" && !strings.Contains(normalized(str(row, "customer_name")+" "+str(row, "order_name")+" "+str(row, "verification_id")+" "+string(search)), normalized(q["q"])) {
				continue
			}
			v := public(row)
			delete(v, "public_token")
			delete(v, "fingerprint")
			delete(v, "input_fingerprint")
			items = append(items, v)
		}
		r = Record{"items": items, "next_cursor": next}
	case req.HTTPMethod == "GET" && len(p) == 3 && p[1] == "verifications":
		v, er := s.DB.Get(ctx, s.Logs, "VERIFY#"+p[2], "META")
		e = er
		if e == nil {
			if v == nil {
				e = errors.New("verificação não encontrada")
			} else {
				r, e = s.verificationResponse(ctx, v)
			}
		}
	default:
		return response(404, Record{"message": "rota não encontrada"})
	}
	if e != nil {
		if errors.Is(e, ErrConflict) {
			return response(409, Record{"message": "registro em uso ou operação já alterada; atualize a consulta"})
		}
		if _, ok := e.(interface{ Code() string }); ok {
			log.Print("printing storage error: ", e)
			return response(503, Record{"message": "falha ao registrar a operação; tente novamente"})
		}
		return response(400, Record{"message": e.Error()})
	}
	return response(200, r)
}
