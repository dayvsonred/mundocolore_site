# Lambda contact

## Build
```powershell
cd "C:\Users\niore\Documents\projeto mundocolore\mundocolore_site\back\contact"
$env:GOOS="linux";$env:GOARCH="amd64";$env:CGO_ENABLED="0";go build -o bootstrap .; Compress-Archive -Path bootstrap -DestinationPath lambda.zip -Force
```

## Deploy (Terraform)
```powershell
cd "C:\Users\niore\Documents\projeto mundocolore\mundocolore_site\back\contact\infra"
terraform init
terraform apply -var "aws_region=us-east-1" -var "dynamodb_table=core" -var "lambda_zip=../lambda.zip"
```

## Exemplo de uso (requests)
```bash
curl -X POST "$BASE_URL/contact/mensagem" \
  -H "Content-Type: application/json" \
  -d '{"nome":"Joao","email":"joao@email.com","mensagem":"Oi","ip":"1.1.1.1","location":"BR","token":"x"}'
```
