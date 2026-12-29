package main

import (
 "context"
 "log"
 "mundocolore/sorteios/pkg/worker"
 "github.com/aws/aws-lambda-go/lambda"
)
func main(){handler,err:=worker.New(context.Background());if err!=nil{log.Fatal("sorteios worker: configuração inválida: ",err)};lambda.Start(handler.Handle)}
