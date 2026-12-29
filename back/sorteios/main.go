package main

import (
	"context"
	"encoding/json"
	"github.com/aws/aws-lambda-go/lambda"
	"log"
	"mundocolore/sorteios/internal/sorteios"
)

func main() {
	app, err := sorteios.NewAWS(context.Background())
	if err != nil {
		log.Fatal("sorteios: configuração inválida: ", err)
	}
	lambda.Start(func(ctx context.Context, raw json.RawMessage) (any, error) { return app.Handle(ctx, raw) })
}
