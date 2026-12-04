import io
import json
import os
import tempfile
import unittest
from contextlib import contextmanager, ExitStack
from pathlib import Path
from unittest.mock import Mock, patch

from PIL import Image
from pypdf import PdfWriter
from pypdf.generic import DecodedStreamObject, DictionaryObject, NameObject, NumberObject

from precoce_catalog_extractor import card_boxes, parse_card, process_priced_catalog


def product_lines(code="BCJ 6505", price="97,40", grade="P AO GG"):
    return [code, "P.BB.F.CJ.00002", f"GRADE {grade}", "BATA E CALCINHA TRICOLINE", "100% ALGODAO"] + ([f"R$ {price}"] if price else [])


def native_catalog(path, cards, columns=2, illustration=False):
    """Small real PDFs exercise native text, layout, cropping and JSON export."""
    writer = PdfWriter()
    width, height = 640, 900
    page = writer.add_blank_page(width=width, height=height)
    font = DictionaryObject({NameObject("/Type"): NameObject("/Font"), NameObject("/Subtype"): NameObject("/Type1"), NameObject("/BaseFont"): NameObject("/Helvetica")})
    image = Image.new("RGB", (30, 40), "#bba675")
    jpeg = io.BytesIO()
    image.save(jpeg, "JPEG")
    stream = DecodedStreamObject()
    stream.set_data(jpeg.getvalue())
    stream.update({NameObject("/Type"): NameObject("/XObject"), NameObject("/Subtype"): NameObject("/Image"), NameObject("/Width"): NumberObject(30), NameObject("/Height"): NumberObject(40), NameObject("/ColorSpace"): NameObject("/DeviceRGB"), NameObject("/BitsPerComponent"): NumberObject(8), NameObject("/Filter"): NameObject("/DCTDecode")})
    page[NameObject("/Resources")] = DictionaryObject({NameObject("/Font"): DictionaryObject({NameObject("/F1"): writer._add_object(font)}), NameObject("/XObject"): DictionaryObject({NameObject("/Im1"): writer._add_object(stream)})})
    rows = max(1, (len(cards) + columns - 1) // columns)
    card_width, card_height = (width - 20) / columns - 10, (height - 20) / rows - 10
    commands = []
    for index, lines in enumerate(cards):
        x, top = 10 + (index % columns) * (card_width + 10), 10 + (index // columns) * (card_height + 10)
        y = height - top - card_height
        commands.append(f"q {card_width} 0 0 {card_height} {x} {y} cm /Im1 Do Q")
        for line_number, line in enumerate(lines):
            line = line.replace("\\", "\\\\").replace("(", "\\(").replace(")", "\\)")
            commands.append(f"BT /F1 8 Tf 1 1 1 rg {x+25} {height-top-15-line_number*12} Td ({line}) Tj ET")
    content = DecodedStreamObject()
    content.set_data("\n".join(commands).encode("latin-1"))
    page[NameObject("/Contents")] = writer._add_object(content)
    if illustration:
        writer.add_blank_page(width=width, height=height)
    with open(path, "wb") as handle:
        writer.write(handle)


class CatalogTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.root = Path(self.temp.name)

    def tearDown(self):
        self.temp.cleanup()

    def run_native(self, cards, columns=2, illustration=False, **kwargs):
        source = self.root / "catalogo.pdf"
        native_catalog(source, cards, columns, illustration)
        with patch("precoce_catalog_extractor.ocr_lines", return_value=[]):
            return process_priced_catalog(source, self.root / "outputs", "2026-VERAO", **kwargs)

    def test_native_four_cards_and_illustration(self):
        codes = ["BCJ 6505", "BVT 6508", "MCJ 6522", "MVT 6562"]
        result = self.run_native([product_lines(code) for code in codes], illustration=True)
        self.assertEqual([r["produto_id"] for r in result.records], codes)
        self.assertEqual(result.ignored_pages, [2])
        self.assertEqual(result.review_count, 0)
        records = json.loads(result.output_json_path.read_text(encoding="utf-8"))
        self.assertEqual(records[0]["codigo_b"], "P.BB.F.CJ.00002")
        self.assertEqual(records[0]["preco_custo"], 97.4)
        self.assertEqual(records[0]["size"], ["P", "M", "G", "GG"])
        self.assertIn("100% ALGODAO", records[0]["descricao"])
        self.assertEqual(records[0]["fonte_extracao"], "texto_pdf")
        self.assertTrue(result.excel_path.is_file())
        for record in records:
            photo = Image.open(result.image_dir / record["imagem"][0])
            self.assertGreater(photo.height, 500)
            # Native text starts 15pt from the card top. All white header
            # pixels must disappear from the public image below the cost.
            self.assertLess(max(photo.convert("L").getextrema()), 230)

    def test_six_cards_numeric_sizes(self):
        result = self.run_native([product_lines(f"MCJ {6500+i}", grade="01 AO 08") for i in range(6)], columns=3)
        self.assertEqual(len(result.records), 6)
        self.assertEqual(result.records[0]["tamanhos_array"], list(range(1, 9)))

    def test_incomplete_record_is_review_only(self):
        result = self.run_native([product_lines(price=None)])
        self.assertEqual(result.records, [])
        self.assertIsNone(result.output_json_path)
        self.assertEqual(result.review_count, 1)
        self.assertIn("Preco de custo", result.report_json_path.read_text(encoding="utf-8"))

    def test_repeated_product_merges_photos(self):
        result = self.run_native([product_lines(), product_lines()])
        self.assertEqual(len(result.records), 1)
        self.assertEqual(len(result.records[0]["imagem"]), 2)

    def test_products_then_images_reuses_reading_and_product_ids(self):
        products = self.run_native([product_lines()], mode="products")
        self.assertIsNone(products.output_json_path)
        self.assertEqual(products.records[0]["imagem"], [])
        self.assertEqual(list(products.image_dir.glob("*.jpg")), [])
        original_data = products.data_json_path.read_bytes()
        progress = []
        with patch("pdfplumber.page.Page.extract_words", side_effect=AssertionError("Images must not repeat text extraction")):
            images = process_priced_catalog(self.root / "catalogo.pdf", self.root / "outputs", "2026-VERAO", mode="images", session_path=products.session_path, progress=progress.append)
        self.assertEqual(images.records[0]["UUID"], products.records[0]["UUID"])
        self.assertEqual(len(images.records[0]["imagem"]), 1)
        self.assertTrue(images.output_json_path.is_file())
        self.assertEqual(products.data_json_path.read_bytes(), original_data)
        self.assertTrue(progress)
        saved = json.loads(products.session_path.read_text(encoding="utf-8"))
        self.assertEqual(saved["output_json_path"], str(images.output_json_path.resolve()))

    def test_images_reject_changed_pdf_collection_or_page_range(self):
        products = self.run_native([product_lines()], mode="products")
        args = (self.root / "catalogo.pdf", self.root / "outputs", "2026-VERAO")
        with self.assertRaisesRegex(Exception, "intervalo"):
            process_priced_catalog(*args, end_page=2, mode="images", session_path=products.session_path)
        with self.assertRaisesRegex(Exception, "colecao"):
            process_priced_catalog(args[0], args[1], "OUTRA", mode="images", session_path=products.session_path)
        native_catalog(args[0], [product_lines("BVT 6508")])
        with self.assertRaisesRegex(Exception, "alterado"):
            process_priced_catalog(*args, mode="images", session_path=products.session_path)
        self.assertEqual(list(products.image_dir.glob("*.jpg")), [])

    def test_images_require_saved_products(self):
        source = self.root / "catalogo.pdf"
        native_catalog(source, [product_lines()])
        with self.assertRaisesRegex(Exception, "Leia os produtos"):
            process_priced_catalog(source, self.root / "outputs", "VERAO", mode="images")

    def test_conflicting_price_blocks_both_records(self):
        result = self.run_native([product_lines(), product_lines(price="99,40")])
        self.assertEqual(result.records, [])
        self.assertEqual(result.review_count, 2)
        self.assertEqual(list(result.image_dir.glob("*.jpg")), [])

    def test_page_range_and_invalid_range(self):
        result = self.run_native([product_lines()], illustration=True, start_page=2, end_page=2)
        self.assertEqual(result.records, [])
        self.assertEqual(result.ignored_pages, [2])
        with self.assertRaisesRegex(Exception, "Intervalo"):
            self.run_native([product_lines()], start_page=2)

    def test_ocr_failure_is_reported_instead_of_silently_ignored(self):
        source = self.root / "scan.pdf"
        native_catalog(source, [], illustration=False)
        with patch("precoce_catalog_extractor.ocr_lines", side_effect=RuntimeError("Tesseract ausente")):
            result = process_priced_catalog(source, self.root / "out", "VERAO")
        self.assertEqual(result.ignored_pages, [])
        self.assertEqual(result.review_count, 1)
        self.assertIn("Tesseract ausente", result.warnings[0])

    def test_supplied_raster_separates_four_cards(self):
        image = Image.open(Path(__file__).parent.parent / "PRECOCE/novo-modelo/img-exemplo.jpg")
        class Page:
            width, height = image.size
            images = []
        self.assertEqual(len(card_boxes(Page(), image)), 4)

    def test_scanned_pdf_uses_ocr_per_card(self):
        source = self.root / "scan.pdf"
        with Image.open(Path(__file__).parent.parent / "PRECOCE/novo-modelo/img-exemplo.jpg") as image:
            image.convert("RGB").save(source, "PDF", resolution=72)
        codes = ["BCJ 6505", "BVT 6508", "MCJ 6522", "MVT 6562"]
        blocks = [[{"text": text, "bottom": (i+1)*14, "confidence": 99} for i, text in enumerate(product_lines(code))] for code in codes]
        with patch("precoce_catalog_extractor.ocr_lines", side_effect=blocks) as ocr:
            result = process_priced_catalog(source, self.root / "out", "VERAO")
        self.assertEqual(ocr.call_count, 4)
        self.assertEqual([r["codigo"] for r in result.records], codes)
        self.assertTrue(all(r["fonte_extracao"] == "ocr" for r in result.records))

    def test_unreadable_card_on_product_page_is_reported(self):
        source = self.root / "scan.pdf"
        with Image.open(Path(__file__).parent.parent / "PRECOCE/novo-modelo/img-exemplo.jpg") as image:
            image.convert("RGB").save(source, "PDF", resolution=72)
        lines = [{"text": text, "bottom": (i+1)*14, "confidence": 99} for i, text in enumerate(product_lines())]
        with patch("precoce_catalog_extractor.ocr_lines", side_effect=[lines, [], [], []]):
            result = process_priced_catalog(source, self.root / "out", "VERAO")
        self.assertEqual(len(result.records), 1)
        self.assertEqual(result.review_count, 3)
        self.assertEqual(result.ignored_pages, [])

    def test_low_confidence_and_multiple_prices_require_review(self):
        lines = [{"text": text, "bottom": (i+1)*10, "confidence": 99} for i, text in enumerate(product_lines())]
        lines[0]["confidence"] = 50
        record = parse_card(lines, 1, 1, "VERAO")
        self.assertTrue(record["revisar"])
        lines[0]["confidence"] = 99
        lines.append({"text": "R$ 150,20", "bottom": 80, "confidence": 99})
        record = parse_card(lines, 1, 1, "VERAO")
        self.assertTrue(any("Mais de um" in issue for issue in record["revisar"]))


class ModelUITests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
        from PySide6.QtWidgets import QApplication
        cls.app = QApplication.instance() or QApplication([])

    @contextmanager
    def prepared_window(self, root, source):
        import cadastrador_app as module
        with ExitStack() as stack:
            for name in ("_restore_session", "refresh_collections", "_ensure_default_dirs", "_load_saved_credentials", "refresh_site_products"):
                stack.enter_context(patch.object(module.MainWindow, name))
            stack.enter_context(patch.object(module.MainWindow, "_read_setting", return_value=""))
            stack.enter_context(patch("precoce_catalog_extractor.ocr_lines", return_value=[]))
            for name in ("information", "warning", "critical"):
                stack.enter_context(patch.object(module.QMessageBox, name))
            window = module.MainWindow()
            window.active_brand_key = "PRECOCE"
            window.active_pending_dir = root / "pending"
            window.active_sent_dir = root / "sent"
            collection = root / "collection"
            for directory in (window.active_pending_dir, window.active_sent_dir, collection):
                directory.mkdir(exist_ok=True)
            label = "2026 - VERAO"
            window.collection_contexts[label] = {"path": collection, "directory_name": "2026-VERAO", "data": {"name": "VERAO", "year": "2026", "slug": "verao"}}
            window.suppress_empty_collection_message = True
            window.collections_list.addItem(label)
            window.collections_list.setCurrentRow(0)
            window.model_combo.setCurrentIndex(1)
            window._model_changed()
            with patch.object(module.QFileDialog, "getOpenFileName", return_value=(str(source), "PDF")):
                window.v1_panel.choose_btn.click()
            try:
                yield window
            finally:
                window.close()

    def run_mode(self, window, mode):
        from PySide6.QtCore import QEventLoop, QTimer
        buttons = {"products": window.v1_panel.products_btn, "images": window.v1_panel.images_btn, "both": window.v1_panel.both_btn, "replace": window.upload_images_btn, "preview": window.preview_clean_images_btn}
        self.assertTrue(buttons[mode].isEnabled())
        buttons[mode].click()
        self.assertIsNotNone(window.thread)
        self.assertFalse(window.v1_panel.choose_btn.isEnabled())
        loop = QEventLoop()
        window.thread.finished.connect(loop.quit)
        timer = QTimer()
        timer.setSingleShot(True)
        timer.timeout.connect(loop.quit)
        timer.start(10000)
        loop.exec()
        timer.stop()
        self.app.processEvents()
        self.assertIsNone(window.thread, "PDF worker did not finish")
        self.assertTrue(window.v1_panel.choose_btn.isEnabled())

    def test_pdf_picker_and_staged_reading_survive_reopening(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            source = root / "outside-collection.pdf"
            native_catalog(source, [product_lines()])
            with self.prepared_window(root, source) as window:
                self.assertEqual(window.v1_panel.source_path, source.resolve())
                self.assertFalse((root / "collection" / source.name).exists())
                self.assertFalse(window.v1_panel.images_btn.isEnabled())
                self.assertFalse(window.upload_products_btn.isEnabled())
                self.run_mode(window, "products")
                self.assertEqual(window.v1_panel.product_count.text(), "1")
                self.assertEqual(window.v1_panel.image_count.text(), "0")
                self.assertTrue(window.v1_panel.images_btn.isEnabled())
                self.assertFalse(window.upload_products_btn.isEnabled())
                uuid_before = json.loads(window.v1_panel.session_path.read_text(encoding="utf-8"))["records"][0]["UUID"]
            with self.prepared_window(root, source) as window:
                self.assertTrue(window.v1_panel.images_btn.isEnabled())
                self.assertEqual(window.v1_panel.product_count.text(), "1")
                self.run_mode(window, "images")
                self.assertEqual(window.v1_panel.image_count.text(), "1")
                self.assertTrue(window.upload_products_btn.isEnabled())
                final = window._v1_product_file(root / "pending")
                records = json.loads(final.read_text(encoding="utf-8"))
                self.assertEqual(records[0]["UUID"], uuid_before)
                source2 = root / "other.pdf"
                native_catalog(source2, [product_lines("BVT 6508")])
                import cadastrador_app as module
                with patch.object(module.QFileDialog, "getOpenFileName", return_value=(str(source2), "PDF")):
                    window.v1_panel.choose_btn.click()
                self.assertFalse(window.v1_panel.images_btn.isEnabled())
                self.assertFalse(window.upload_products_btn.isEnabled())
                self.assertEqual(window.v1_panel.product_count.text(), "—")

    def test_read_everything_prepares_preview_and_upload(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            source = root / "catalog.pdf"
            native_catalog(source, [product_lines()])
            with self.prepared_window(root, source) as window:
                self.run_mode(window, "both")
                self.assertEqual(window.v1_panel.table.rowCount(), 1)
                self.assertEqual(window.v1_panel.table.item(0, 0).text(), "BCJ 6505")
                self.assertEqual(window.v1_panel.image_count.text(), "1")
                self.assertTrue(window.upload_products_btn.isEnabled())
                self.assertFalse(window.upload_images_btn.isEnabled())

    def test_replace_mode_uses_pending_file_without_recreating_product(self):
        import cadastrador_app as module
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            source = root / "catalog.pdf"
            native_catalog(source, [product_lines()])
            with self.prepared_window(root, source) as window:
                self.run_mode(window, "both")
                window.token = "token"
                window.active_history_dir = root / "history"
                window.active_pending_images_dir = root / "pending" / "IMAGEMS"
                window.active_sent_images_dir = root / "sent" / "IMAGEMS"
                window.active_sent_images_dir.mkdir(exist_ok=True)
                window.site_upload_mode.setCurrentIndex(1)
                self.assertTrue(window.upload_products_btn.isHidden())
                self.assertTrue(window.upload_images_btn.isEnabled())
                remote = {"id": "existing-product-id", "produto_id": "BCJ 6505", "size": ["P", "M", "G", "GG"], "images": ["old.jpg"], "price": 190}
                def activate(token, remote_id, names):
                    return dict(remote, images=names, archived_images=[{"name": "old.jpg", "is_active": False}])
                with patch.object(module, "fetch_products_api", return_value=[remote]) as fetch, patch.object(module, "upload_product_image_api", return_value={}) as upload, patch.object(module, "replace_product_images_api", side_effect=activate) as replace, patch.object(module, "import_products_file_api") as create:
                    self.run_mode(window, "replace")
                create.assert_not_called()
                self.assertEqual(upload.call_args.args[1], "existing-product-id")
                self.assertEqual(replace.call_args.args[1], "existing-product-id")
                fetch.assert_called_once_with("token", "PRECOCE", "2026", "verao")
                self.assertTrue(window._v1_product_file(root / "pending").is_file())
                window.site_upload_mode.setCurrentIndex(0)
                self.assertFalse(window.upload_products_btn.isHidden())
                self.assertTrue(window.upload_products_btn.isEnabled())

    def test_precoce_model_selection_preserves_other_brands(self):
        import cadastrador_app as module
        from contextlib import ExitStack
        with ExitStack() as stack:
            for name in ("_restore_session", "refresh_collections", "_ensure_default_dirs", "_load_saved_credentials"):
                stack.enter_context(patch.object(module.MainWindow, name))
            stack.enter_context(patch.object(module.MainWindow, "_read_setting", return_value=""))
            window = module.MainWindow()
            window.active_brand_key = "PRECOCE"
            window._model_changed()
            self.assertFalse(window.model_box.isHidden())
            self.assertTrue(window.priced_catalog_btn.isHidden())
            window.model_combo.setCurrentIndex(1)
            self.assertTrue(window.price_pdf_combo.isHidden())
            self.assertFalse(window.priced_catalog_btn.isHidden())
            window.active_brand_key = "UP-BABY"
            window._model_changed()
            self.assertTrue(window.model_box.isHidden())
            self.assertTrue(window.priced_catalog_btn.isHidden())
            self.assertFalse(window.price_pdf_combo.isHidden())
            self.assertEqual(window.brand_workspace.styleSheet(), "")
            self.assertTrue(window.upload_products_btn.isEnabled())
            window.close()

    def test_checkbox_cleans_first_upload_and_resend_from_sent_images(self):
        import cadastrador_app as module
        from price_image_cleaner import PriceRemovalResult
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            source = root / "catalog.pdf"
            native_catalog(source, [product_lines()])
            with self.prepared_window(root, source) as window:
                self.run_mode(window, "both")
                window.token = "token"
                window.active_history_dir = root / "history"
                window.active_pending_images_dir = root / "pending" / "IMAGEMS"
                window.active_sent_images_dir = root / "sent" / "IMAGEMS"
                window.active_sent_images_dir.mkdir(exist_ok=True)
                window.settings = Mock()
                product_file = window._v1_product_file(root / "pending")
                product = json.loads(product_file.read_text(encoding="utf-8"))[0]
                original = window.active_pending_images_dir / product["imagem"][0]
                original_bytes = original.read_bytes()
                product_file.replace(root / "sent" / product_file.name)
                clean = root / "clean.jpg"
                Image.new("RGB", (150, 150), "green").save(clean)
                remote = {"id": "site-id", "produto_id": "BCJ 6505", "size": ["P", "M", "G", "GG"], "images": ["old.jpg"], "price": 190}
                def activate(token, remote_id, names):
                    remote.update(images=names, archived_images=[{"name": "old.jpg", "is_active": False}])
                    return dict(remote)
                window.v1_panel.remove_prices_check.setChecked(True)
                self.assertTrue(window.remove_prices_check.isChecked())
                self.assertTrue(window.preview_clean_images_btn.isEnabled())
                self.assertEqual(window.site_upload_mode.currentData(), "register")
                with patch.object(module, "prepare_price_free_image", return_value=PriceRemovalResult(clean, 1)) as prepare, patch.object(module, "fetch_products_api", side_effect=lambda *args: [dict(remote)]), patch.object(module, "upload_product_image_api", return_value={}) as upload, patch.object(module, "replace_product_images_api", side_effect=activate) as replace, patch.object(module, "import_products_file_api") as create:
                    self.run_mode(window, "replace")
                    self.assertEqual(upload.call_args.args[2], clean)
                    self.assertEqual(original.read_bytes(), original_bytes)
                    original.replace(window.active_sent_images_dir / original.name)
                    upload.reset_mock()
                    replace.reset_mock()
                    self.run_mode(window, "replace")
                    upload.assert_not_called()
                    replace.assert_not_called()
                    create.assert_not_called()
                    self.assertEqual(prepare.call_args.args[0].parent, window.active_sent_images_dir)
                self.assertEqual(remote["price"], 190)

    def test_price_preview_never_uploads_and_setting_is_per_pdf(self):
        import cadastrador_app as module
        from price_image_cleaner import PriceRemovalResult
        from types import SimpleNamespace
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            source = root / "catalog.pdf"
            other = root / "other.pdf"
            native_catalog(source, [product_lines()])
            native_catalog(other, [product_lines("BVT 6508")])
            with self.prepared_window(root, source) as window:
                self.run_mode(window, "both")
                window.active_pending_images_dir = root / "pending" / "IMAGEMS"
                window.active_sent_images_dir = root / "sent" / "IMAGEMS"
                values = {}
                window.settings = SimpleNamespace(setValue=lambda key, value: values.update({key: value}))
                with patch.object(window, "_read_setting", side_effect=lambda key: values.get(key, "")):
                    window.remove_prices_check.setChecked(True)
                    with patch.object(module, "prepare_price_free_image", return_value=PriceRemovalResult(root / "clean.jpg", 1)), patch.object(module.QDesktopServices, "openUrl") as open_folder, patch.object(module, "upload_product_image_api") as upload:
                        self.run_mode(window, "preview")
                    upload.assert_not_called()
                    open_folder.assert_called_once()
                    with patch.object(module.QFileDialog, "getOpenFileName", return_value=(str(other), "PDF")):
                        window.v1_panel.choose_btn.click()
                    self.assertFalse(window.remove_prices_check.isChecked())
                    with patch.object(module.QFileDialog, "getOpenFileName", return_value=(str(source), "PDF")):
                        window.v1_panel.choose_btn.click()
                    self.assertTrue(window.remove_prices_check.isChecked())
                    self.assertTrue(window.v1_panel.remove_prices_check.isChecked())

    def test_photo_only_pdf_preserves_existing_values_and_never_imports_data(self):
        import cadastrador_app as module
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            source = root / "without-price.pdf"
            native_catalog(source, [product_lines(price=None)])
            remote = {"id": "existing-site-id", "produto_id": "BCJ 6505", "description": "Produto do site", "size": ["P", "M", "G", "GG"], "images": ["old.jpg"], "price": 190}
            with self.prepared_window(root, source) as window:
                window.token = "token"
                window.settings = Mock()
                window.active_history_dir = root / "history"
                window.active_pending_images_dir = root / "pending" / "IMAGEMS"
                window.active_sent_images_dir = root / "sent" / "IMAGEMS"
                window.remove_prices_check.setChecked(True)
                window.v1_panel.source_mode.setCurrentIndex(1)
                self.assertFalse(window.remove_prices_check.isChecked())
                self.assertFalse(window.v1_panel.products_btn.isEnabled())
                self.assertFalse(window.v1_panel.both_btn.isEnabled())
                self.assertTrue(window.v1_panel.images_btn.isEnabled())
                self.assertFalse(window.site_upload_mode.isEnabled())
                def activate(token, product_id, names):
                    return dict(remote, images=names, archived_images=[{"name": "old.jpg", "is_active": False}])
                with patch.object(module, "fetch_products_api", return_value=[remote]), patch.object(module, "upload_product_image_api", return_value={}) as upload, patch.object(module, "replace_product_images_api", side_effect=activate), patch.object(module, "import_products_file_api") as create, patch.object(module, "prepare_price_free_image") as cleanup:
                    self.run_mode(window, "images")
                    self.assertEqual(window.v1_panel.table.item(0, 3).text(), "—")
                    self.assertTrue(window.upload_products_btn.isHidden())
                    self.assertTrue(window.upload_images_btn.isEnabled())
                    self.run_mode(window, "replace")
                create.assert_not_called()
                cleanup.assert_not_called()
                self.assertEqual(upload.call_args.args[1], "existing-site-id")
                self.assertEqual(remote["price"], 190)
            with self.prepared_window(root, source) as restored:
                restored.v1_panel.source_mode.setCurrentIndex(1)
                self.assertEqual(restored.v1_panel.table.rowCount(), 1)
                self.assertEqual(restored.v1_panel.table.item(0, 3).text(), "—")
                self.assertTrue(restored.upload_products_btn.isHidden())

    def test_upload_selection_keeps_models_separate_and_rejects_stale_v1(self):
        import cadastrador_app as module
        from contextlib import ExitStack
        with ExitStack() as stack, tempfile.TemporaryDirectory() as temp:
            for name in ("_restore_session", "refresh_collections", "_ensure_default_dirs", "_load_saved_credentials"):
                stack.enter_context(patch.object(module.MainWindow, name))
            stack.enter_context(patch.object(module.MainWindow, "_read_setting", return_value=""))
            window = module.MainWindow()
            window.active_brand_key = "PRECOCE"
            window.active_pending_dir = Path(temp)
            default = Path(temp) / "VERAO_produtos_com_imagens_20260101.json"
            v1 = Path(temp) / "VERAO_produtos_com_imagens_v1_20260102.json"
            default.write_text("[]")
            v1.write_text("[]")
            self.assertEqual(window._latest_products_file(Path(temp), "VERAO"), default)
            window.model_combo.setCurrentIndex(1)
            self.assertEqual(window._latest_products_file(Path(temp), "VERAO"), v1)
            report = Path(temp) / "VERAO_v1_revisao_20260103.json"
            report.write_text('{"produtos_prontos":0}')
            os.utime(report, (v1.stat().st_mtime + 1, v1.stat().st_mtime + 1))
            self.assertIsNone(window._latest_products_file(Path(temp), "VERAO"))
            window.close()


if __name__ == "__main__":
    unittest.main()
