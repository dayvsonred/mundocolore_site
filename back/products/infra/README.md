# Infra Lambda lb_mundocolore-products

## Rotas

- `POST /products/brands` cria marca e prefixo no bucket.
- `GET /products/brands` lista marcas cadastradas.
- `POST /products/collections` cria colecao e prefixos `marca/ano/colecao/`.
- `GET /products/collections?brand=UP-BABY&year=2026` lista colecoes.
- `POST /products/import-file` cadastra os produtos de um JSON gerado pelo cadastrador.
- `POST /products/{id}/images` envia uma imagem base64 para um produto ja cadastrado.
- `PATCH /products/{id}/images` define a imagem principal e move essa imagem para a primeira posicao dos arrays.
- `DELETE /products/{id}/images` exclui uma imagem do bucket e dos arrays, desde que o produto mantenha ao menos uma imagem.
- `POST /products` cadastra um produto individual. Aceita imagem em base64 para upload na pasta S3 da colecao ou nomes/caminhos de imagens ja existentes.
- `GET /products` lista produtos ativos com paginacao e filtros `brand`, `year`, `collection`, `type`, `category`, `produto_id`, `limit`, `last_key`.
- `GET /products?include_inactive=true` lista tambem produtos inativos para administracao.
- `GET /products/{id}` busca um produto especifico.
- `PATCH /products/{id}` atualiza dados do produto, incluindo `is_active`.
- `DELETE /products/{id}` deleta o produto.

## Substituir fotos e inativar as anteriores

Depois de enviar todas as fotos novas por `POST /products/{id}/images`, use
a mesma rota PATCH de imagem principal com:

```json
{
  "image_name": "nova-1.jpg",
  "image_names": ["nova-1.jpg", "nova-2.jpg"],
  "archive_previous": true
}
```

Todas as imagens indicadas precisam existir no produto. A primeira vira a
principal e somente as selecionadas ficam em `images`, `image_keys`, `image_urls`,
`image` e `image_url`. As demais sao preservadas em `archived_images` com nome,
chave S3, URL, data de arquivamento e `is_active=false`. Nao ha exclusao no S3.
O arquivo inteiro de referencias e atualizado em uma unica gravacao no DynamoDB.
As respostas para clientes omitem o historico de imagens arquivadas.

Sem `archive_previous`, o PATCH continua apenas definindo a imagem principal,
como no gerenciador atual do site. Nao e necessaria uma nova rota no API Gateway.

## Busca eficiente no DynamoDB

A tabela `mundocolore-products` usa `PAY_PER_REQUEST` e ja tem indices para evitar scan:

- `collection-index`: principal para catalogo por colecao. Use `GET /products?brand=UP-BABY&year=2026&collection=inverno-verao-a`.
- `brand-index`: lista produtos de uma marca. Use `GET /products?brand=UP-BABY`.
- `product-id-index`: busca por codigo do produto. Use `GET /products?produto_id=46584`.
- `entity-type-index`: lista marcas, colecoes ou produtos.

Para manter o custo baixo no tier free, prefira consultar por `collection` ou `brand` em vez de listar tudo.

## Variaveis de Ambiente

```text
TABLE_NAME=mundocolore-products
IMAGE_BUCKET=mundocolorestore-imagems
IMAGE_BASE_URL=https://mundocolorestore-imagems.s3.sa-east-1.amazonaws.com
```

## Build da Lambda

Execute estes comandos no PowerShell para entrar na pasta da lambda, atualizar as dependencias Go, compilar o binario Linux esperado pela AWS Lambda e gerar o arquivo `lambda.zip` usado pelo Terraform em `infra/main.tf`.

```powershell
cd "C:\Users\niore\Documents\projeto mundocolore\mundocolore_site\back\products"
go mod tidy; $env:GOOS = "linux"; $env:GOARCH = "amd64"; go build -o bootstrap main.go; Compress-Archive -Path bootstrap -DestinationPath lambda.zip -Force
```

O arquivo final deve ficar em:

```text
C:\Users\niore\Documents\projeto mundocolore\mundocolore_site\back\products\lambda.zip
```

## Deploy

```powershell
cd "C:\Users\niore\Documents\projeto mundocolore\mundocolore_site\back\products\infra"
$env:AWS_PROFILE="mundocolore"
terraform init
terraform plan
terraform apply
```

Depois de criar ou alterar recursos/metodos do API Gateway, publique novamente o stage usado pelo site e pelo cadastrador:

```powershell
aws apigateway create-deployment --rest-api-id b8i4etrh23 --stage-name prod --profile mundocolore --region sa-east-1
```

## Exemplo de Produto

O cadastramento individual e a importacao de arquivo aceitam os campos opcionais
`codigo_b` e `composicao` para catalogos como o Precoce V1. Esses campos sao
preservados no DynamoDB e nas respostas do produto. O codigo principal completo
continua em `produto_id`, inclusive quando contem letras e espacos.

```json
{
  "brand": "UP-BABY",
  "year": "2026",
  "collection": "inverno-verao-a",
  "produto_id": "46688",
  "descricao": "CONJUNTO INFANTIL",
  "tamanho_original": "4 a 8",
  "tamanhos_array": [4, 5, 6, 7, 8],
  "preco": "114.90",
  "imagem": [
    "A_00e06a69-e8ce-4553-8ea4-6569c31d1a90_46688_4-5-6-7-8_1.jpg"
  ],
  "cores": ["120000"]
}
```

Para upload direto da imagem, envie `image_base64` e `image_file_name`, ou uma lista em `upload_images`.
Quando a imagem e enviada em `image_base64`, a lambda salva o arquivo em `brand/year/collection_slug/` no bucket `IMAGE_BUCKET`.
O produto salvo retorna o caminho explicito em `s3_prefix`, `image_keys`, `image_urls`, `image` e `image_url`.
Quando a imagem ja existe no S3, envie o nome/caminho em `imagem` ou `images`.
Para ocultar um produto do catalogo publico sem apagar, envie `{"is_active": false}` em `PATCH /products/{id}`.

Para definir a imagem principal ou excluir uma imagem, envie o nome cadastrado no corpo da requisicao:

```json
{
  "image_name": "A_uuid_46584_1-2-3_2.jpg"
}
```

Use esse corpo em `PATCH /products/{id}/images` para definir a principal ou em
`DELETE /products/{id}/images` para excluir. A imagem principal sempre fica no
indice zero de `images`, `image_keys` e `image_urls` e tambem atualiza `image` e
`image_url`.

## Importacao do cadastrador

O arquivo final do cadastrador e enviado em base64 para preservar a lista gerada localmente:

```json
{
  "file_name": "2025-VERAO-A_produtos_com_imagens_20260518_111914.json",
  "content_base64": "<json em base64>",
  "brand": "UP-BABY",
  "year": "2025",
  "collection": "VERAO-A"
}
```

Cada produto do arquivo e cadastrado com o `UUID` do JSON como `id`. Para anexar uma imagem desse produto depois:

```json
{
  "file_name": "A_uuid_46584_1-2-3.jpg",
  "content_base64": "<imagem em base64>",
  "content_type": "image/jpeg"
}
```

Envie esse payload para `POST /products/{id}/images`, usando o `UUID` do produto no lugar de `{id}`.

Quando o produto vier direto do JSON do cadastrador sem `brand`, `year` ou `collection`, envie esses valores na query string:

```text
POST /products?brand=UP-BABY&year=2025&collection=VERAO-A
```
