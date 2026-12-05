package main

import (
	"github.com/aws/aws-lambda-go/lambda"
	"lb_mundocolore-orders-danfe/internal/danfe"
)

func main() { lambda.Start(danfe.HandleRequest) }
