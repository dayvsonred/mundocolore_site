import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from PIL import Image
import test_precoce_catalog as fixtures
from unpriced_catalog_extractor import _identify, _read_photo, _words_for_card, process_unpriced_catalog_images
from precoce_catalog_extractor import _lines, _sort_card_boxes, card_boxes


class UnpricedCatalogTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.root = Path(self.temp.name)
        self.source = self.root / "sem-preco.pdf"
        self.remote = {"id": "site-id", "produto_id": "BCJ 6505", "description": "Descricao ja cadastrada", "size": ["P", "M", "G", "GG"], "cost_price": 97.4, "price": 190}

    def tearDown(self):
        self.temp.cleanup()

    def run_catalog(self, cards, products=None):
        fixtures.native_catalog(self.source, cards)
        with patch("unpriced_catalog_extractor._ocr_words", return_value=[]):
            return process_unpriced_catalog_images(self.source, self.root / "out", "2026-VERAO", products if products is not None else [self.remote])

    def test_pdf_without_price_keeps_whole_photo_and_existing_product_data(self):
        result = self.run_catalog([fixtures.product_lines(price=None)])
        self.assertEqual(len(result.records), 1)
        record = result.records[0]
        self.assertEqual(record["UUID"], "site-id")
        self.assertEqual(record["preco_custo"], 97.4)
        self.assertEqual(record["descricao"], self.remote["description"])
        self.assertTrue(record["somente_imagens"])
        with Image.open(result.image_dir / record["imagem"][0]) as photo:
            # Native white header remains: no crop borrowed from a priced PDF.
            self.assertGreater(max(photo.convert("L").getextrema()), 235)
        self.assertEqual(self.remote["price"], 190)

    def test_image_only_does_not_require_or_invent_a_cost(self):
        remote = dict(self.remote)
        remote.pop("cost_price")
        result = self.run_catalog([["BCJ 6505"]], [remote])
        self.assertEqual(len(result.records), 1)
        self.assertIsNone(result.records[0]["preco_custo"])
        self.assertEqual(result.records[0]["id"], "site-id")

    def test_unknown_and_ambiguous_products_are_review_only(self):
        unknown = self.run_catalog([fixtures.product_lines("BVT 9999", price=None)])
        self.assertEqual(unknown.records, [])
        self.assertEqual(unknown.review_count, 1)
        self.assertIsNone(unknown.output_json_path)
        duplicate = self.run_catalog([fixtures.product_lines(price=None)], [self.remote, dict(self.remote, id="another-id")])
        self.assertEqual(duplicate.records, [])
        self.assertEqual(duplicate.review_count, 1)

    def test_reordered_repeated_products_keep_distinct_photos(self):
        other = dict(self.remote, id="other-id", produto_id="BVT 6508")
        result = self.run_catalog([fixtures.product_lines(code, price=None) for code in ("BCJ 6505", "BVT 6508", "BCJ 6505", "BVT 6508")], [self.remote, other])
        self.assertEqual(len(result.records), 2)
        names = [name for record in result.records for name in record["imagem"]]
        self.assertEqual(len(set(names)), 4)
        self.assertTrue(all((result.image_dir / name).is_file() for name in names))

    def test_no_existing_products_cannot_create_products_from_photo_pdf(self):
        with self.assertRaisesRegex(Exception, "Nenhum produto cadastrado"):
            self.run_catalog([fixtures.product_lines(price=None)], [])

    def test_eight_photos_with_lower_right_native_labels_are_associated_in_order(self):
        from pypdf import PdfReader, PdfWriter
        from pypdf.generic import DecodedStreamObject, NameObject
        codes = [f"M2VT {6500+i}" for i in range(8)]
        fixtures.native_catalog(self.source, [[] for _ in codes], columns=4)
        writer = PdfWriter()
        writer.clone_document_from_reader(PdfReader(self.source))
        page = writer.pages[0]
        content = page.get_contents().get_data().decode("latin-1")
        width, height = (640-20)/4-10, (900-20)/2-10
        for index, code in enumerate(codes):
            x = 10 + (index % 4)*(width+10)
            y = 900 - (10 + (index//4)*(height+10)) - height
            content += f"\nBT /F1 6 Tf 1 1 1 rg {x+width-65} {y+15} Td ({code}) Tj ET"
            content += f"\nBT /F1 6 Tf 1 1 1 rg {x+width-70} {y+5} Td (GRADE P AO GG) Tj ET"
        stream = DecodedStreamObject()
        stream.set_data(content.encode("latin-1"))
        page[NameObject("/Contents")] = writer._add_object(stream)
        writer.write(self.source)
        products = [dict(self.remote, id=f"site-{i}", produto_id=code) for i, code in enumerate(codes)]
        with patch("unpriced_catalog_extractor._footer_ocr_lines", side_effect=AssertionError("Native labels must be read directly")):
            result = process_unpriced_catalog_images(self.source, self.root / "out", "2026-VERAO", products)
        self.assertEqual([r["codigo"] for r in result.records], codes)
        self.assertEqual(result.review_count, 0)
        self.assertEqual([r["posicao"] for r in result.records], list(range(1, 9)))
        self.assertTrue(all(r["fontes_imagens"][0]["leitura_codigo"] == "texto_pdf" for r in result.records))

    def test_row_sort_handles_small_top_alignment_differences(self):
        boxes = [(0, 0.3, 200, 300.3), (220, 0, 420, 300), (440, 1, 640, 301), (660, .1, 860, 300.1), (0, 320, 200, 620)]
        self.assertEqual([box[0] for box in _sort_card_boxes(boxes)], [0, 220, 440, 660, 0])

    def test_eight_scanned_cards_are_separated_without_fixed_coordinates(self):
        from PIL import ImageDraw
        image = Image.new("RGB", (920, 650), "white")
        draw = ImageDraw.Draw(image)
        for row in range(2):
            for column in range(4):
                x, y = 20+column*220, 15+row*320
                draw.rectangle((x, y, x+205, y+300), fill=(185, 166, 120))
        class Page:
            width, height = image.size
            images = []
        boxes = card_boxes(Page(), image)
        self.assertEqual(len(boxes), 8)
        self.assertEqual(sorted(boxes[:4], key=lambda b: b[0]), boxes[:4])
        self.assertTrue(all(box[1] > boxes[0][1] for box in boxes[4:]))

    def test_caption_outside_photo_is_assigned_to_its_own_lower_right_corner(self):
        boxes = [(0, 0, 200, 300), (220, 0, 420, 300)]
        words = [dict(text="BCJ", x0=130, x1=155, top=304, bottom=312), dict(text="6505", x0=160, x1=195, top=304, bottom=312)]
        self.assertEqual(_words_for_card(words, boxes[0], boxes), words)
        self.assertEqual(_words_for_card(words, boxes[1], boxes), [])

    def test_code_confidence_ignores_unrelated_low_confidence_photo_noise(self):
        words = [dict(text="_", x0=0, x1=10, top=10, bottom=20, confidence=0), dict(text="BCJ", x0=100, x1=125, top=10, bottom=20, confidence=90), dict(text="6505", x0=130, x1=160, top=10, bottom=20, confidence=95)]
        matched = _identify(_lines(words), {"bcj6505": {"BCJ 6505"}}, [self.remote])
        self.assertEqual(matched["id"], "site-id")
        self.assertIsNone(_identify(_lines(words), {"6505": {"6505"}}, [dict(self.remote, produto_id="6505")]))

    def test_footer_retry_reads_code_without_changing_characters_or_using_full_photo(self):
        bad = [{"text": "BC) 6505", "confidence": 85}]
        good = [{"text": "BCJ 6505", "confidence": 95}]
        with patch("unpriced_catalog_extractor._footer_ocr_lines", return_value=iter([bad, good])), patch("unpriced_catalog_extractor._ocr_words") as full:
            matched, _, source = _read_photo(Image.new("RGB", (200, 300)), [], {"bcj6505": {"BCJ 6505"}}, [self.remote])
        self.assertEqual(matched["id"], "site-id")
        self.assertEqual(source, "ocr_rodape_direito")
        full.assert_not_called()


if __name__ == "__main__":
    unittest.main()
