import hashlib
import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock, patch

from PIL import Image, ImageDraw

from price_image_cleaner import PriceRemovalError, PriceRemovalResult, cover_price_boxes, prepare_price_free_image, price_boxes


def word(text, x0, x1, top=20, bottom=40, confidence=95):
    return dict(text=text, x0=x0, x1=x1, top=top, bottom=bottom, confidence=confidence)


class PriceCleanerTests(unittest.TestCase):
    def test_only_currency_and_amount_are_selected(self):
        words = [word("BCJ", 10, 45), word("6505", 50, 90), word("R$", 150, 177), word("1.234,56", 181, 270)]
        self.assertEqual(price_boxes(words), [(150, 20, 271, 41)])
        self.assertEqual(price_boxes([word("R$97,40", 10, 100)]), [(10, 20, 101, 41)])
        self.assertEqual(price_boxes([word("R", 10, 20), word("$", 22, 30), word("97,40", 34, 75)]), [(10, 20, 76, 41)])
        self.assertEqual(price_boxes([word("RS6505", 10, 100)]), [])

    def test_unreadable_or_merged_price_is_not_silently_uploaded(self):
        for words in ([word("R$", 10, 40)], [word("R$97,40", 10, 100, confidence=20)], [word("CODIGO/R$97,40", 10, 160)]):
            with self.assertRaises(PriceRemovalError):
                price_boxes(words)
        with self.assertRaises(PriceRemovalError):
            price_boxes([word("R$", 10, 35), word("97,40", 500, 560)])

    def test_cover_removes_only_price_preserves_adjacent_fields_and_source(self):
        background = (185, 166, 120)
        image = Image.new("RGB", (400, 200), background)
        draw = ImageDraw.Draw(image)
        draw.rectangle((30, 20, 70, 40), fill="blue")
        draw.rectangle((150, 20, 230, 40), fill="white")
        before = image.tobytes()
        cleaned, count = cover_price_boxes(image, [(150, 20, 231, 41), (152, 21, 234, 42)])
        self.assertEqual(count, 1)
        self.assertEqual(cleaned.getpixel((180, 30)), background)
        self.assertEqual(cleaned.getpixel((232, 30)), background)
        self.assertEqual(cleaned.getpixel((50, 30)), (0, 0, 255))
        self.assertEqual(image.tobytes(), before)

    def test_transparency_is_preserved(self):
        image = Image.new("RGBA", (160, 100), (0, 0, 0, 0))
        ImageDraw.Draw(image).rectangle((30, 22, 60, 28), fill=(255, 255, 255, 255))
        cleaned, _ = cover_price_boxes(image, [(20, 20, 100, 40)])
        self.assertEqual(cleaned.getpixel((40, 25))[3], 0)
        self.assertEqual(cleaned.getpixel((0, 0))[3], 0)

    def test_upload_copy_cache_and_original_integrity(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            source = root / "original.png"
            image = Image.new("RGB", (400, 200), (180, 160, 120))
            ImageDraw.Draw(image).rectangle((150, 20, 230, 40), fill="white")
            image.save(source)
            original_hash = hashlib.sha256(source.read_bytes()).hexdigest()
            words = [word("R$", 150, 175), word("97,40", 180, 230)]
            with patch("price_image_cleaner._ocr_words", return_value=words) as ocr:
                first = prepare_price_free_image(source, root / "clean")
                second = prepare_price_free_image(source, root / "clean")
            self.assertEqual(ocr.call_count, 2)
            self.assertTrue(second.cached)
            self.assertEqual(first.image_path, second.image_path)
            self.assertEqual(first.prices_removed, 1)
            self.assertNotEqual(first.image_path, source)
            self.assertEqual(hashlib.sha256(source.read_bytes()).hexdigest(), original_hash)
            with Image.open(first.image_path) as cleaned:
                self.assertLess(max(cleaned.getpixel((180, 30))), 200)

    def test_no_price_preserves_exact_bytes_and_ocr_failure_stops_cleaning(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            source = root / "image.png"
            Image.new("RGB", (100, 100), "red").save(source)
            with patch("price_image_cleaner._ocr_words", return_value=[]):
                result = prepare_price_free_image(source, root / "clean")
            self.assertEqual(result.prices_removed, 0)
            self.assertEqual(result.image_path.read_bytes(), source.read_bytes())
            with patch("price_image_cleaner._ocr_words", side_effect=RuntimeError("Tesseract missing")):
                with self.assertRaisesRegex(PriceRemovalError, "Tesseract missing"):
                    prepare_price_free_image(source, root / "failed")

    def test_replacement_hash_uses_cleaned_bytes_and_uploads_the_copy(self):
        from product_image_replacement import replace_existing_images
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            raw = root / "raw.jpg"
            clean = root / "clean.jpg"
            raw.write_bytes(b"photo with price")
            clean.write_bytes(b"photo without price")
            local = {"produto_id": "6505", "imagem": [raw.name]}
            remote = {"id": "site-id", "images": ["old.jpg"]}
            upload = Mock()
            activate = Mock(side_effect=lambda token, product_id, names: {"id": product_id, "images": names, "archived_images": [{"name": "old.jpg", "is_active": False}]})
            result = replace_existing_images("token", local, remote, [root], root / "history", upload_image=upload, activate_images=activate, prepare_image=lambda path: clean)
            self.assertEqual(upload.call_args.args[2], clean)
            saved = json.loads(result.journal_path.read_text())
            self.assertEqual(saved["images"][0]["sha256"], hashlib.sha256(clean.read_bytes()).hexdigest())
            self.assertEqual(raw.read_bytes(), b"photo with price")

    def test_cleaning_failure_prevents_upload_and_activation(self):
        from product_image_replacement import replace_existing_images
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            (root / "raw.jpg").write_bytes(b"original")
            upload, activate = Mock(), Mock()
            with self.assertRaises(PriceRemovalError):
                replace_existing_images("token", {"imagem": ["raw.jpg"]}, {"id": "site-id", "images": ["old.jpg"]}, [root], root / "history", upload_image=upload, activate_images=activate, prepare_image=Mock(side_effect=PriceRemovalError("unreadable price")))
            upload.assert_not_called()
            activate.assert_not_called()


if __name__ == "__main__":
    unittest.main()
