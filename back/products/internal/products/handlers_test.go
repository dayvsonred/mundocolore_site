package products

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

func TestReplaceProductImagesArchivesOldFilesAndKeepsProductData(t *testing.T) {
	product := Product{
		ID: "existing", Price: 190, CostPrice: 97.4, Stock: 12, IsActive: true,
		S3Prefix: "PRECOCE/2026/verao/", Image: "https://images/old.jpg", ImageURL: "https://images/old.jpg",
		Images:    []string{"old.jpg", "new.jpg", "new2.jpg"},
		ImageKeys: []string{"PRECOCE/2026/verao/old.jpg", "PRECOCE/2026/verao/new.jpg", "PRECOCE/2026/verao/new2.jpg"},
		ImageURLs: []string{"https://images/old.jpg", "https://images/new.jpg", "https://images/new2.jpg"},
	}
	updated, err := replaceProductImages(product, []string{"new.jpg", "new2.jpg"})
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(updated.Images) != "[new.jpg new2.jpg]" || updated.Image != "https://images/new.jpg" || updated.ImageURL != updated.Image {
		t.Fatalf("wrong visible images: %+v", updated)
	}
	if len(updated.ArchivedImages) != 1 || updated.ArchivedImages[0].Name != "old.jpg" || updated.ArchivedImages[0].IsActive || updated.ArchivedImages[0].ArchivedAt == "" {
		t.Fatalf("old file not archived: %+v", updated.ArchivedImages)
	}
	if updated.ArchivedImages[0].Key != "PRECOCE/2026/verao/old.jpg" || updated.ArchivedImages[0].URL != "https://images/old.jpg" {
		t.Fatalf("lost archived file location: %+v", updated.ArchivedImages)
	}
	if updated.ID != product.ID || updated.Price != product.Price || updated.CostPrice != product.CostPrice || updated.Stock != product.Stock || updated.IsActive != product.IsActive {
		t.Fatal("image replacement modified product data")
	}
	again, err := replaceProductImages(updated, []string{"new.jpg", "new2.jpg"})
	if err != nil || len(again.ArchivedImages) != 1 {
		t.Fatalf("repeated activation duplicated archive: %v, %+v", err, again.ArchivedImages)
	}
	public, err := json.Marshal(sanitizeProductForCustomer(updated))
	if err != nil || strings.Contains(string(public), "old.jpg") || strings.Contains(string(public), "archived_images") {
		t.Fatalf("customer response exposes inactive image: %s, %v", public, err)
	}
}

func TestReplaceProductImagesRequiresEveryNewFileBeforeChangingReferences(t *testing.T) {
	product := Product{Images: []string{"old.jpg", "new.jpg"}, Image: "old.jpg"}
	_, err := replaceProductImages(product, []string{"new.jpg", "missing.jpg"})
	if err == nil || product.Image != "old.jpg" || fmt.Sprint(product.Images) != "[old.jpg new.jpg]" || len(product.ArchivedImages) != 0 {
		t.Fatalf("incomplete upload changed original product: %+v, %v", product, err)
	}
	if _, err := replaceProductImages(product, nil); err == nil {
		t.Fatal("must not allow a product with no displayed images")
	}
}

func TestReplaceProductImagesPreservesHistoryAndCanReactivateUploadedVersion(t *testing.T) {
	product := Product{
		S3Prefix: "brand/", Images: []string{"current.jpg", "restored.jpg"},
		ArchivedImages: []ArchivedProductImage{{Name: "older.jpg", Key: "brand/older.jpg", ArchivedAt: "2025-01-01"}, {Name: "restored.jpg", Key: "brand/restored.jpg"}},
	}
	updated, err := replaceProductImages(product, []string{"restored.jpg"})
	if err != nil || len(updated.ArchivedImages) != 2 {
		t.Fatalf("unexpected history: %+v, %v", updated.ArchivedImages, err)
	}
	if updated.ArchivedImages[0].Name != "older.jpg" || updated.ArchivedImages[0].ArchivedAt != "2025-01-01" || updated.ArchivedImages[1].Name != "current.jpg" {
		t.Fatalf("historical images were lost or active image stayed archived: %+v", updated.ArchivedImages)
	}
	if updated.IsActive {
		t.Fatal("replacing images must not reactivate an inactive product")
	}
}

func TestManageImageRequestAcceptsReplacementWithoutChangingLegacyPrimaryRequest(t *testing.T) {
	req, err := parseManageProductImageRequest(events.APIGatewayProxyRequest{Body: `{"archive_previous":true,"image_names":["new.jpg","new2.jpg"]}`})
	if err != nil || !req.ArchivePrevious || len(req.ImageNames) != 2 {
		t.Fatalf("invalid replacement request: %+v, %v", req, err)
	}
	legacy, err := parseManageProductImageRequest(events.APIGatewayProxyRequest{Body: `{"image_name":"new.jpg"}`})
	if err != nil || legacy.ArchivePrevious || manageProductImageTarget(legacy) != "new.jpg" {
		t.Fatalf("legacy site request changed: %+v, %v", legacy, err)
	}
}

func TestPrecoceImportPreservesSecondaryCodeAndComposition(t *testing.T) {
	productFile := `[{"produto_id":"BCJ 6505","codigo_b":"P.BB.F.CJ.00002","composicao":"100% ALGODAO","preco_custo":97.40,"size":["P","M","G","GG"]}]`
	body := fmt.Sprintf(`{"file_name":"precoce.json","content_base64":"%s","brand":"PRECOCE","year":"2026","collection":"VERAO"}`, base64.StdEncoding.EncodeToString([]byte(productFile)))
	_, products, err := parseImportProductsFileRequest(body)
	if err != nil || len(products) != 1 {
		t.Fatalf("parse Precoce import: %v, products %d", err, len(products))
	}
	if products[0].ProductID != "BCJ 6505" || products[0].CodigoB != "P.BB.F.CJ.00002" || products[0].Composicao != "100% ALGODAO" {
		t.Fatalf("lost catalog fields: %+v", products[0])
	}
	stored := Product{ProductID: products[0].ProductID, CodigoB: products[0].CodigoB, Composicao: products[0].Composicao}
	raw, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]interface{}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["codigo_b"] != "P.BB.F.CJ.00002" || decoded["composicao"] != "100% ALGODAO" {
		t.Fatalf("metadata missing from product response: %s", raw)
	}
}

func TestParseImportProductsFileRequestAcceptsTextSizes(t *testing.T) {
	productFile := `[
		{
			"UUID": "text-size-product",
			"produto_id": "46594",
			"tamanho_original": "P a G",
			"tamanho_inicio": "P",
			"tamanho_fim": "G",
			"tamanhos_array": ["P", "M", "G"]
		}
	]`
	body := fmt.Sprintf(
		`{"file_name":"2025-VERAO-A_produtos_com_imagens.json","content_base64":"%s","brand":"UP-BABY","year":"2025","collection":"VERAO-A"}`,
		base64.StdEncoding.EncodeToString([]byte(productFile)),
	)

	_, products, err := parseImportProductsFileRequest(body)
	if err != nil {
		t.Fatalf("parse import file: %v", err)
	}
	if len(products) != 1 {
		t.Fatalf("expected 1 product, got %d", len(products))
	}

	sizes := sizeValuesToStrings(products[0].SizesArray)
	if got := fmt.Sprint(sizes); got != "[P M G]" {
		t.Fatalf("expected text sizes, got %s", got)
	}
	if sizeValueToInt(products[0].SizeStart) != 0 || sizeValueToInt(products[0].SizeEnd) != 0 {
		t.Fatalf("text size boundaries should not be stored as numeric boundaries")
	}
}

func TestCalculateSpreadPrice(t *testing.T) {
	if got := calculateSpreadPrice(100, 30); got != 130 {
		t.Fatalf("expected 130, got %.2f", got)
	}
	if got := calculateSpreadPrice(99.99, 10); got != 109.99 {
		t.Fatalf("expected rounded 109.99, got %.2f", got)
	}
}

func TestSanitizeProductForCustomerHidesCostAndSpread(t *testing.T) {
	product := sanitizeProductForCustomer(Product{
		Price:           130,
		CostPrice:       100,
		CostPriceRaw:    "100.00",
		SpreadPercent:   30,
		SpreadIsDefault: true,
	})
	if product.Price != 130 {
		t.Fatalf("selling price should remain visible")
	}
	if product.CostPrice != 0 || product.CostPriceRaw != "" || product.SpreadPercent != 0 {
		t.Fatalf("cost and spread should be hidden from customer response")
	}
}

func TestApplyCollectionToProductsUpdatesAssociatedFields(t *testing.T) {
	products := []Product{{
		Collection:       "Old name",
		Price:            100,
		CostPrice:        80,
		SpreadPercent:    10,
		ReleaseDate:      "2025-01-01",
		FinalizationDate: "2025-02-01",
	}}
	collection := Collection{
		Name:                 "New name",
		SpreadDefaultPercent: 25,
		DisplayStartAt:       "2026-03-01",
		DisplayEndAt:         "2026-04-01",
		HideFromCatalog:      true,
	}

	applyCollectionToProducts(products, collection, "2026-06-07T12:00:00Z")

	product := products[0]
	if product.Collection != collection.Name {
		t.Fatalf("expected collection name %q, got %q", collection.Name, product.Collection)
	}
	if product.Price != 100 || product.SpreadPercent != 25 || !product.SpreadIsDefault {
		t.Fatalf("expected price and default spread to be recalculated, got price %.2f and spread %.2f", product.Price, product.SpreadPercent)
	}
	if product.ReleaseDate != collection.DisplayStartAt || product.DisplayStartAt != collection.DisplayStartAt {
		t.Fatalf("expected collection start date to be applied to product")
	}
	if product.FinalizationDate != collection.DisplayEndAt || product.DisplayEndAt != collection.DisplayEndAt {
		t.Fatalf("expected collection end date to be applied to product")
	}
	if !product.HideFromCatalog {
		t.Fatalf("expected catalog visibility flag to be applied to product")
	}
}

func TestNormalizeCollectionCouponsSupportsUpToFive(t *testing.T) {
	coupons, err := normalizeCollectionCoupons([]CollectionCoupon{
		{Code: " cupom1 ", SpreadReductionPercent: 5, PaymentMethods: []string{" PIX ", "credit_card", "pix", "boleto"}},
		{Code: "cupom2", SpreadReductionPercent: 10},
		{Code: "cupom3", SpreadReductionPercent: 15},
		{Code: "cupom4", SpreadReductionPercent: 20},
		{Code: "cupom5", SpreadReductionPercent: 25},
	}, "", nil)
	if err != nil {
		t.Fatalf("normalize coupons: %v", err)
	}
	if len(coupons) != 5 || coupons[0].Code != "CUPOM1" {
		t.Fatalf("expected five normalized coupons, got %#v", coupons)
	}
	if got := fmt.Sprint(coupons[0].PaymentMethods); got != "[pix credit_card]" {
		t.Fatalf("expected only supported, unique payment methods, got %s", got)
	}
}

func TestNormalizeCollectionCouponsRejectsMoreThanFiveAndDuplicates(t *testing.T) {
	sixCoupons := make([]CollectionCoupon, 6)
	for index := range sixCoupons {
		sixCoupons[index] = CollectionCoupon{Code: fmt.Sprintf("CUPOM%d", index), SpreadReductionPercent: 5}
	}
	if _, err := normalizeCollectionCoupons(sixCoupons, "", nil); err == nil {
		t.Fatalf("expected more than five coupons to fail")
	}
	if _, err := normalizeCollectionCoupons([]CollectionCoupon{
		{Code: "DUPLICADO", SpreadReductionPercent: 5},
		{Code: " duplicado ", SpreadReductionPercent: 10},
	}, "", nil); err == nil {
		t.Fatalf("expected duplicated coupon code to fail")
	}
}

func TestNormalizeCollectionCouponsMigratesLegacyCoupon(t *testing.T) {
	reduction := 12.5
	coupons, err := normalizeCollectionCoupons(nil, " antigo ", &reduction)
	if err != nil {
		t.Fatalf("normalize legacy coupon: %v", err)
	}
	if len(coupons) != 1 || coupons[0].Code != "ANTIGO" || coupons[0].SpreadReductionPercent != reduction {
		t.Fatalf("expected legacy coupon to be migrated, got %#v", coupons)
	}
}

func TestApplyProductOptionDefaults(t *testing.T) {
	product := Product{}
	applyProductOptionDefaults(&product)

	if got := fmt.Sprint(product.Size); got != "[UNICO]" {
		t.Fatalf("expected default size UNICO, got %s", got)
	}
	if product.SizeOriginal != "UNICO" {
		t.Fatalf("expected default original size UNICO, got %q", product.SizeOriginal)
	}
	if got := fmt.Sprint(product.Colors); got != "[9999999]" {
		t.Fatalf("expected default color 9999999, got %s", got)
	}
}

func TestNormalizeProductColorsKeepsRegisteredColors(t *testing.T) {
	colors := normalizeProductColors([]string{" 120000 ", "120000", "AZUL"})
	if got := fmt.Sprint(colors); got != "[120000 AZUL]" {
		t.Fatalf("expected normalized registered colors, got %s", got)
	}
}

func TestImageFileNameIncludesSizesAndSequence(t *testing.T) {
	fileName := imageFileName(
		"product-uuid",
		"62504",
		[]string{"4", "5", "6", "7", "8"},
		"4 a 8",
		3,
		"image/jpeg",
	)
	if fileName != "A_product-uuid_62504_4-5-6-7-8_3.jpg" {
		t.Fatalf("unexpected image file name %q", fileName)
	}
}

func TestImageFileNameKeepsOriginalRuleForFirstImage(t *testing.T) {
	fileName := imageFileName(
		"product-uuid",
		"62504",
		[]string{"4", "5", "6", "7", "8"},
		"4 a 8",
		1,
		"image/jpeg",
	)
	if fileName != "A_product-uuid_62504_4-5-6-7-8.jpg" {
		t.Fatalf("unexpected first image file name %q", fileName)
	}
}

func TestNextImageSequenceUsesExistingHighestNumber(t *testing.T) {
	imageNames := []string{
		"A_uuid_62504_4-5-6-7-8.jpg",
		"A_uuid_62504_4-5-6-7-8_2.jpg",
		"A_uuid_62504_4-5-6-7-8_7.jpg",
	}
	if got := nextImageSequence(imageNames); got != 8 {
		t.Fatalf("expected next image sequence 8, got %d", got)
	}
}

func TestSetPrimaryProductImageReordersEveryImageArray(t *testing.T) {
	product := Product{
		Images:      []string{"first.jpg", "second.jpg", "third.jpg"},
		ImageKeys:   []string{"brand/first.jpg", "brand/second.jpg", "brand/third.jpg"},
		ImageURLs:   []string{"https://cdn.example/first.jpg", "https://cdn.example/second.jpg", "https://cdn.example/third.jpg"},
		Image:       "https://cdn.example/first.jpg",
		ImageURL:    "https://cdn.example/first.jpg",
		ImageBucket: "images",
	}

	updated, err := setPrimaryProductImage(product, "https://cdn.example/third.jpg")
	if err != nil {
		t.Fatalf("set primary image: %v", err)
	}
	if updated.Images[0] != "third.jpg" || updated.ImageKeys[0] != "brand/third.jpg" {
		t.Fatalf("expected third image first, got %#v and %#v", updated.Images, updated.ImageKeys)
	}
	if updated.ImageURL != "https://cdn.example/third.jpg" || updated.Image != updated.ImageURL {
		t.Fatalf("unexpected main image %q / %q", updated.Image, updated.ImageURL)
	}
}

func TestRemoveProductImageKeepsAtLeastOneAndUpdatesMainImage(t *testing.T) {
	product := Product{
		S3Prefix:  "brand/2026/collection/",
		Images:    []string{"first.jpg", "second.jpg"},
		ImageKeys: []string{"brand/2026/collection/first.jpg", "brand/2026/collection/second.jpg"},
		ImageURLs: []string{"https://cdn.example/first.jpg", "https://cdn.example/second.jpg"},
		Image:     "https://cdn.example/first.jpg",
		ImageURL:  "https://cdn.example/first.jpg",
	}

	updated, imageKey, err := removeProductImage(product, "first.jpg")
	if err != nil {
		t.Fatalf("remove product image: %v", err)
	}
	if imageKey != "brand/2026/collection/first.jpg" {
		t.Fatalf("unexpected image key %q", imageKey)
	}
	if len(updated.Images) != 1 || updated.Images[0] != "second.jpg" {
		t.Fatalf("unexpected remaining images %#v", updated.Images)
	}
	if updated.ImageURL != "https://cdn.example/second.jpg" {
		t.Fatalf("unexpected main image %q", updated.ImageURL)
	}

	if _, _, err := removeProductImage(updated, "second.jpg"); err == nil {
		t.Fatal("expected deleting the last image to fail")
	}
}

func TestProductImageIdentifierSupportsEncodedURL(t *testing.T) {
	got := productImageIdentifier("https://cdn.example/brand/image%20two.jpg?version=2")
	if got != "image two.jpg" {
		t.Fatalf("unexpected image identifier %q", got)
	}
}

func TestMoneyValueRoundsAndRejectsNegativeValues(t *testing.T) {
	value := 123.456
	if got := moneyValue(&value); got != 123.46 {
		t.Fatalf("expected 123.46, got %.2f", got)
	}
	negative := -1.0
	if got := moneyValue(&negative); got != 0 {
		t.Fatalf("expected negative value to become zero, got %.2f", got)
	}
}

func TestExtractCollectionIDFromPathDecodesEscapedHash(t *testing.T) {
	want := "COLLECTION#UP-BABY#2025#verao-a"
	got := extractCollectionIDFromPath("/prod/products/collections/COLLECTION%23UP-BABY%232025%23verao-a")
	if got != want {
		t.Fatalf("expected collection id %q, got %q", want, got)
	}
}

func TestExtractCollectionIDFromRecalculatePathDecodesEscapedHash(t *testing.T) {
	want := "COLLECTION#UP-BABY#2025#verao-a"
	got := extractCollectionIDFromRecalculatePath("/prod/products/collections/COLLECTION%23UP-BABY%232025%23verao-a/recalculate-spread")
	if got != want {
		t.Fatalf("expected collection id %q, got %q", want, got)
	}
}
