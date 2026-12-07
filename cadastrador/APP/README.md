# Cadastrador Mundo Colore

Aplicacao local em Python/PySide6 para preparar produtos do site `mundocolorestore.com`.

## DANFE e pedidos manuais

A tela inicial inclui **Importar DANFE-XML** e **Cadastrar pedidos por CSV**.
Selecione a marca e a coleção existentes; para CSV, escolha um pedido ou crie um
com nome. Confira a prévia antes de confirmar. Erros de linha impedem a gravação.
Pedidos repetidos são preservados. Nomes e tamanhos são normalizados no backend.
Tamanho vazio, nulo ou zero recebe `U` (tamanho único); preço vazio ou nulo recebe
`0`. Esses valores já aparecem normalizados na prévia antes da confirmação.
Clientes novos ficam como rascunho, editáveis no menu **Clientes manuais** do site.
Possíveis clientes existentes exigem escolha explícita para evitar misturar homônimos.
O PDF pode ser anexado no menu **Notas DANFE** após a importação do XML.

A prévia mostra **Preço de custo**, **Valor de venda** e **Spread (%)**. O custo
usa `prod/vUnCom` do XML com prioridade, mesmo quando zero. Na ausência da tag,
usa `VALOR` do CSV; sem ambos, zero. A coluna `VALOR` é opcional no CSV e seu
conteúdo não substitui o custo do XML. A venda é o custo acrescido do spread da
coleção ou da nota vinculada. Exemplo: R$ 84,90 com 30% = R$ 110,37.
O botão **Atualizar spread** em **Notas DANFE** no site altera o percentual de
um arquivo específico e atualiza os preços de venda dos pedidos vinculados.

Consulte contratos, limites e publicação em [orders_danfe](../../back/orders_danfe/README.md).

## Como instalar

No terminal, dentro da pasta `cadastrador\APP`:

cd "C:\Users\niore\Documents\projeto mundocolore\mundocolore_site\cadastrador\APP"

```powershell
python -m venv .venv
.\.venv\Scripts\python -m pip install -r requirements.txt
```

Para OCR de PDFs escaneados, tambem e necessario instalar:

- Tesseract OCR no Windows
- Poppler para o `pdf2image`

## Como abrir

Na pasta `cadastrador`, de dois cliques em **Abrir Cadastrador.bat**.
O arquivo usa o ambiente `APP\.venv` existente e abre a janela sem precisar
digitar comandos. Se ocorrer uma falha, uma mensagem mostra o caminho de
`APP\erro_inicializacao.log`.

Alternativa pelo terminal:

```powershell
.\.venv\Scripts\python cadastrador_app.py
```

## Precoce: modelos de cadastramento

Ao selecionar a marca **PRECOCE**, escolha o modelo no topo da tela:

- **default**: fluxo atual. Primeiro processe o PDF da tabela de precos e produtos;
  depois busque as fotos no PDF do catalogo de imagens.
- **V1 - imagem com preco e codigo e descrição**: um unico PDF com os dados
  comerciais junto de cada foto. Nao precisa de tabela de precos separada.

No V1:

1. Selecione a colecao na lista a esquerda e escolha o modelo V1.
2. Use **Selecionar PDF…** para abrir um arquivo de qualquer pasta,
   ou escolha um PDF ja listado. Nao e necessario copiar o arquivo para a colecao.
   Se necessario, ajuste o intervalo de paginas.
3. Em **Escolha a leitura**, use uma destas opcoes:
   - **Ler produtos**: extrai os codigos, descricoes, grades e precos, sem salvar fotos.
   - **Extrair imagens**: fica disponivel depois da leitura dos produtos e usa essa
     leitura salva para associar e recortar as fotos, sem repetir o OCR dos dados.
   - **Ler tudo**: prepara produtos e imagens em uma unica execucao.
4. Confira o resumo e a tabela na etapa **Confira o resultado**. Use **Conferir
   planilha** para abrir as abas `produtos`, `revisar` e `avisos`. Quando houver
   fotos, a coluna `Fotos` mostra uma miniatura; dois cliques abrem a imagem.
5. Na etapa **Envie para o site**, use **Enviar dados dos produtos** e depois
   **Enviar imagens**. Os botoes sao liberados conforme a preparacao e o envio.

A tela V1 tem layout proprio, progresso durante a leitura e contadores de
produtos, imagens e itens para revisao. O layout default e o das outras marcas
continuam usando a tela anterior.

Voce pode fechar o aplicativo entre a leitura dos produtos e a extracao das
imagens: a leitura e restaurada ao selecionar o mesmo PDF, colecao e intervalo
de paginas. Se o PDF for alterado ou as paginas mudarem, leia os produtos novamente.

Os arquivos de envio de cada modelo ficam separados na selecao do aplicativo.
O processamento local nao envia produtos automaticamente.

O V1 prefere texto nativo do PDF e usa Tesseract local para paginas escaneadas.
O Tesseract pode estar no PATH, na instalacao padrao do Windows ou no caminho
definido por `TESSERACT_CMD`. Instale pelo menos o idioma `por` ou `eng`.
O renderizador do pdfplumber ja incluido nas dependencias dispensa Poppler no V1.

Cada regiao de produto e analisada separadamente, usando imagens do PDF ou
espacos entre os blocos, sem fixar quatro produtos por pagina. Paginas sem
bloco comercial sao ignoradas. Registros incompletos, OCR com baixa confianca,
grades nao reconhecidas ou codigos repetidos com dados divergentes vao para
revisao e nao entram no arquivo de importacao. Falhas do OCR aparecem no relatorio.
Catalogos sem separacao visual clara podem exigir revisao manual do layout.

O JSON preserva `codigo`, `codigo_b`, `tamanho`, descricao com composicao,
`composicao`, `preco_custo` numerico, moeda, pagina, posicao e origem da extracao.
Tambem fornece `produto_id`, `UUID`, tamanhos e `imagem` no formato usado pelo
cadastro atual. O codigo principal completo, incluindo letras, e o `produto_id`.
As fotos sao recortadas abaixo do cabecalho comercial para excluir o custo.
Nao sao inventadas cores ou valores ausentes.

Saidas em `{MARCA}\1_PRODUTOS_PARA_CADASTRA`:

- `{COLECAO}_produtos_com_imagens_v1_*.json`: produtos prontos para enviar.
- `{COLECAO}_v1_conferencia_*.xlsx`: produtos, revisoes, paginas ignoradas e avisos.
- `{COLECAO}_v1_revisao_*.json`: rastreabilidade e pendencias da extracao.
- `{COLECAO}_v1_dados_*.json`: dados dos produtos, antes das imagens.
- `{COLECAO}_v1_sessao_*.json`: leitura salva para retomar a extracao das fotos.
- `IMAGEMS\*.jpg`: imagens individuais sem o cabecalho de precos.

A lambda `back/products` foi ajustada para armazenar `codigo_b` e `composicao`.
Esses campos adicionais dependem da publicacao dessa versao da API; o codigo
principal, descricao, precos, tamanhos e imagens usam o contrato ja existente.
Nenhuma publicacao e feita ao abrir ou testar o cadastrador.

Testes locais, a partir da pasta `cadastrador`:

```powershell
.\APP\.venv\Scripts\python -m unittest discover -s APP -p test_precoce_catalog.py -v
```

## Usar um PDF sem precos somente para substituir fotos

Na marca **PRECOCE**, modelo **V1**, a etapa **Escolha o PDF** permite selecionar
o tipo **PDF somente para substituir imagens (pode ser sem precos)**.

1. Selecione a marca e a colecao onde os produtos ja estao cadastrados.
2. Escolha esse tipo de PDF e selecione o catalogo sem precos.
3. Deixe a remocao de precos desmarcada e clique em **Extrair imagens**.
4. Confira as fotos associadas e use **Substituir imagens no site**.

O app identifica os codigos no PDF e procura os produtos da colecao no site.
O layout com oito fotos por pagina e codigo/grade no canto inferior direito
de cada foto e reconhecido. O app separa os quadros, usa o texto nativo quando
disponivel e prioriza o OCR do rodape direito em imagens escaneadas. Tambem
considera legendas nativas imediatamente abaixo ou a direita da propria foto.
Uma leitura imprecisa nao e corrigida inventando letras ou numeros: passa por
outra tentativa de OCR ou fica no relatorio para revisao. A ordem e da esquerda
para a direita, de cima para baixo, tolerando pequenos desalinhamentos dos quadros.
Nao e necessario ler uma tabela de precos ou outro PDF primeiro. Nao e usada
a posicao das fotos de um catalogo diferente: as imagens sao separadas a partir
do arquivo escolhido e o quadro completo da foto e preservado.

Somente as imagens sao enviadas. Os precos, descricoes e demais dados existentes
nao sao reenviados, zerados ou substituidos por campos vazios. O botao de envio
de dados fica bloqueado nesse modo. Caso o custo nao esteja disponivel na
consulta, a tabela mostra um traco em vez de inventar um valor.

Produtos ausentes, codigos ambiguos e leituras de baixa confianca ficam no
relatorio de revisao. O PDF precisa ter codigos identificaveis para a associacao
automatica. Produtos novos devem ser cadastrados pelo fluxo com dados e precos.

## Remover precos visiveis das imagens

Marque **O PDF tem precos (R$). Remover os precos das fotos ao enviar ou reenviar**
na area de envio. No Precoce V1, a mesma opcao tambem aparece junto a escolha do
PDF; os dois checkboxes ficam sincronizados. A escolha e lembrada para cada PDF.

Depois de preparar os produtos e imagens, use **Conferir imagens sem preco**.
O app faz OCR local, identifica trechos monetarios iniciados por `R$` e cobre
somente esses trechos com uma cor obtida do fundo proximo. As copias ficam em
`1_PRODUTOS_PARA_CADASTRA\IMAGENS_SEM_PRECO`, sem modificar as fotos originais.
O botao abre essa pasta para conferencia antes de enviar; nao faz upload.

As copias conferidas sao reutilizadas no envio e na substituicao de imagens.
O codigo, tamanho, descricao e valor de custo do cadastro nao sao alterados.
Se um marcador `R$` for reconhecido mas o valor estiver ilegivel ou misturado
a outro campo, a imagem nao e enviada e a pendencia aparece no resultado.
Se nenhum preco for identificado, a copia mantem os bytes do original.
Confira a previa, especialmente em arquivos de baixa resolucao ou fundos com textura.

Com a opcao marcada, **Enviar imagens sem preco** utiliza o mecanismo de
substituicao de imagens: envia as copias limpas e, apos confirmar o envio,
arquiva as imagens anteriores para que uma versao antiga com preco nao continue
na galeria. No fluxo normal, envie primeiro os dados dos produtos. No modo de
substituicao, o produto ja existente e localizado pelo codigo e grade.
Esse mecanismo usa a versao **3.9.0** da lambda `products`, descrita abaixo.

No Precoce V1, o recorte do cabecalho comercial ja feito durante a extracao
continua funcionando; a verificacao adicional tambem atende imagens preparadas
anteriormente e outros modelos de catalogo.

## Reenviar somente as imagens de produtos existentes

Na area **Cadastro no site** (ou etapa **4. Envie para o site** do Precoce V1),
escolha **Somente substituir imagens de produtos existentes**. Depois clique
em **Substituir imagens no site**. Nao use o envio de dados nesse modo.

O app usa o arquivo preparado com produtos e imagens; ele pode estar na pasta
de pendentes ou na de enviados. No V1, e usada a leitura selecionada na tela.
O produto e procurado pelo codigo e grade dentro da marca, ano e colecao
selecionados. O ID ja existente no site e usado, mesmo que a nova extracao
tenha gerado outro UUID. Produtos ausentes nao sao criados e correspondencias
ambiguas sao separadas como pendencias, sem escolher um produto arbitrariamente.

Todas as fotos novas de cada produto sao enviadas antes de confirmar a troca.
Depois, a primeira foto nova vira principal; as demais fotos novas ficam na
galeria. As fotos anteriores ficam em `archived_images` com `is_active=false`,
fora das listas de imagens exibidas ao cliente, e seus arquivos permanecem no S3.
O produto continua com seu status atual. Precos e demais dados nao sao reenviados.

Se o upload falhar, a troca daquele produto nao e confirmada e as fotos antigas
continuam ativas. Fotos novas ja recebidas podem permanecer adicionadas a galeria;
uma nova tentativa reaproveita os envios concluidos. Os nomes remotos incluem uma
identificacao dos arquivos para evitar sobrescrever uma foto antiga antes da troca.

Os arquivos locais das fotos sao preservados para novas tentativas. O historico
fica em `{MARCA}\1_PRODUTOS_HISTORICO\SUBSTITUICOES_IMAGENS`.

Esse modo depende da versao **3.9.0** da lambda `products`, preparada localmente.
Publique a API antes de usar a substituicao; o app verifica se a API confirmou
a troca e o arquivamento. A troca usa as mesmas rotas de upload e de imagem
principal do site, com uma opcao adicional para arquivar as anteriores.

## Fluxo geral

- Tela simples de login antes da tela inicial.
- Usuario, senha e token ficam salvos localmente pelo `QSettings` para evitar redigitacao.
- Tela inicial com botoes das marcas carregadas de `GET /products/brands`.
- Fluxo completo de processamento disponivel para todas as marcas retornadas pela API.
- Cria uma pasta local usando `brand_key`, busca as colecoes cadastradas em `GET /products/collections`, cria uma pasta para cada colecao e exibe seu conteudo.
- Ao abrir uma colecao vazia, informa o local em que devem ser adicionados o PDF da tabela de valores e o PDF do catalogo de produtos com as imagens.
- A pasta historica `UP_BABY` continua sendo usada pela marca `UP-BABY`; as demais usam o `brand_key` sem acentos.
- Lista os PDFs da colecao escolhida.
- Permite escolher qual PDF e a tabela de valores e qual e o catalogo de produtos.
- Mostra a quantidade de paginas de cada PDF.
- Processa e valida a tabela de valores e salva JSON/XLSX na pasta de trabalho da marca.
- Valida a tabela de valores e gera relatorio JSON/XLSX com uma aba `revisar` para conferir divergencias ou linhas ambiguas.
- Busca imagens no PDF do catalogo usando o JSON de tabela mais recente da colecao.
- Salva imagens em `..\{MARCA}\1_PRODUTOS_PARA_CADASTRA\IMAGEMS`.
- Gera um novo JSON com os atributos `imagem` e `cores`.
- Consulta e exibe os produtos ja cadastrados no backend para a marca e colecao selecionadas.
- Mostra os defaults atuais da colecao retornados pelo backend, incluindo spread e credito Colore.
- Envia o JSON final pela rota `POST /products/import-file` com `brand`, `year`, `collection` e `collection_slug` da API.
- Le o JSON enviado, envia as imagens uma a uma por `POST /products/{id}/images` e move os arquivos aceitos para a pasta de enviados da marca.
- Mantem historico e cadastro local de cores separados por marca.

```text
..\{MARCA}\1_PRODUTOS_PARA_CADASTRA
```

## API

Por padrao, o app usa a API publicada em:

```text
https://b8i4etrh23.execute-api.sa-east-1.amazonaws.com/prod
```

Para apontar para outro ambiente antes de abrir o app:

```powershell
$env:MUNDOCOLORE_API_URL = "https://sua-api/prod"
```

O login usa `POST /login` com o header Basic esperado pela lambda. O token retornado e enviado no header Bearer ao buscar marcas, colecoes com configuracao de precos, produtos com dados administrativos e ao enviar dados ou imagens para a lambda `products`. Tokens expirados retornam o aplicativo para a tela de login.
