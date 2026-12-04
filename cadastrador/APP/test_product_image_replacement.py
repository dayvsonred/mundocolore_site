import copy
import json
import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock, patch

from product_image_replacement import (
    ImageReplacementError, ReplacementApiNotSupported, active_image_names,
    replace_existing_images, resolve_existing_product,
)


class ReplacementTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.root = Path(self.temp.name)
        self.images = self.root / "images"
        self.images.mkdir()
        (self.images / "new.jpg").write_bytes(b"new-photo-a")
        (self.images / "new2.jpg").write_bytes(b"new-photo-b")
        self.local = {"UUID": "new-extraction-uuid", "produto_id": "BCJ 6505", "size": ["P", "M", "G", "GG"], "imagem": ["new.jpg", "new2.jpg"]}
        self.remote = {"id": "existing-site-id", "produto_id": "BCJ 6505", "size": ["P", "M", "G", "GG"], "images": ["old.jpg"], "image_urls": ["https://images/old.jpg"], "image": "https://images/old.jpg", "price": 190, "is_active": True}
        self.upload = Mock()
        self.activate = Mock(side_effect=self.commit)

    def tearDown(self):
        self.temp.cleanup()

    def commit(self, token, product_id, names):
        updated = dict(self.remote)
        updated.update(images=list(names), image_urls=[f"https://images/{name}" for name in names], image=f"https://images/{names[0]}", archived_images=[{"name": name, "is_active": False} for name in active_image_names(self.remote) if name not in names])
        return updated

    def replace(self, remote=None):
        return replace_existing_images("token", self.local, remote or self.remote, [self.images], self.root / "history", upload_image=self.upload, activate_images=self.activate)

    def test_match_uses_existing_id_and_grade_instead_of_new_uuid(self):
        matched = resolve_existing_product(self.local, [self.remote])
        self.assertEqual(matched["id"], "existing-site-id")
        alternate = dict(self.remote, id="other-grade", size=["10", "12"])
        self.assertEqual(resolve_existing_product(self.local, [alternate, self.remote])["id"], "existing-site-id")
        self.assertIsNone(resolve_existing_product(dict(self.local, produto_id="9999"), [self.remote]))
        with self.assertRaises(ImageReplacementError):
            resolve_existing_product(self.local, [dict(self.remote), dict(self.remote, id="duplicate")])

    def test_upload_all_before_archiving_and_keep_product_data(self):
        calls = []
        self.upload.side_effect = lambda token, product_id, path, **kwargs: calls.append(("upload", product_id, kwargs["file_name"]))
        def activate(token, product_id, names):
            self.assertEqual(len(calls), 2)
            self.assertEqual(self.remote["images"], ["old.jpg"])
            calls.append(("activate", product_id, names))
            return self.commit(token, product_id, names)
        self.activate.side_effect = activate
        before = copy.deepcopy(self.remote)
        result = self.replace()
        self.assertEqual([call[0] for call in calls], ["upload", "upload", "activate"])
        self.assertTrue(all(call[1] == "existing-site-id" for call in calls))
        self.assertNotIn("old.jpg", active_image_names(result.product))
        self.assertEqual(result.product["price"], before["price"])
        self.assertEqual(result.product["is_active"], before["is_active"])
        self.assertEqual(self.remote, before)
        self.assertTrue((self.images / "new.jpg").is_file())
        self.assertEqual(json.loads(result.journal_path.read_text())["phase"], "complete")

    def test_partial_upload_does_not_deactivate_old_photos(self):
        self.upload.side_effect = [None, RuntimeError("upload failed")]
        with self.assertRaisesRegex(RuntimeError, "upload failed"):
            self.replace()
        self.activate.assert_not_called()
        self.assertEqual(self.remote["images"], ["old.jpg"])
        journal = json.loads(next((self.root / "history").glob("*.json")).read_text())
        self.assertEqual(journal["phase"], "uploading")
        self.assertEqual(len(journal["uploaded"]), 1)

    def test_retry_reuses_successful_uploads_and_preserves_history(self):
        uploaded_names = []
        def upload(token, product_id, path, **kwargs):
            if len(uploaded_names) == 1:
                raise OSError("temporary failure")
            uploaded_names.append(kwargs["file_name"])
        self.upload.side_effect = upload
        with self.assertRaises(OSError):
            self.replace()
        self.remote["images"].extend(uploaded_names)
        self.upload.reset_mock(side_effect=True)
        result = self.replace()
        self.assertEqual(self.upload.call_count, 1)
        self.assertEqual(result.uploaded_count, 1)
        self.assertEqual(json.loads(result.journal_path.read_text())["previous_images"], ["old.jpg"])

    def test_completed_retry_never_uploads_twice(self):
        first = self.replace()
        self.upload.reset_mock()
        self.activate.reset_mock()
        second = self.replace(first.product)
        self.assertTrue(second.already_current)
        self.upload.assert_not_called()
        self.activate.assert_not_called()
        self.assertEqual(json.loads(second.journal_path.read_text())["previous_images"], ["old.jpg"])

    def test_new_content_gets_new_remote_names(self):
        first = self.replace()
        (self.images / "new.jpg").write_bytes(b"a-different-photo")
        self.remote = first.product
        second = self.replace()
        self.assertTrue(set(first.product["images"]).isdisjoint(second.product["images"]))

    def test_old_api_is_not_reported_as_success(self):
        self.activate.side_effect = lambda token, product_id, names: dict(self.remote, images=names + ["old.jpg"])
        with self.assertRaises(ReplacementApiNotSupported):
            self.replace()
        journal = json.loads(next((self.root / "history").glob("*.json")).read_text())
        self.assertEqual(journal["phase"], "activating")

    def test_all_files_are_checked_before_upload(self):
        (self.images / "new2.jpg").unlink()
        with self.assertRaisesRegex(ImageReplacementError, "nao encontrada"):
            self.replace()
        self.upload.assert_not_called()
        self.activate.assert_not_called()

    def test_patch_uses_same_site_endpoint_with_archive_option(self):
        import cadastrador_app as module
        with patch.object(module, "_request_json", return_value={}) as request:
            module.replace_product_images_api("token", "remote/id", ["one.jpg", "two.jpg"])
        args, kwargs = request.call_args
        self.assertEqual(args[0], "/products/remote%2Fid/images")
        self.assertEqual(kwargs["method"], "PATCH")
        self.assertEqual(json.loads(kwargs["data"]), {"image_name": "one.jpg", "image_names": ["one.jpg", "two.jpg"], "archive_previous": True})


class ReplacementWorkerTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
        from PySide6.QtWidgets import QApplication
        cls.app = QApplication.instance() or QApplication([])

    def test_worker_skips_missing_and_ambiguous_products_without_creation(self):
        import cadastrador_app as module
        local = [{"produto_id": "missing"}, {"produto_id": "duplicate"}]
        remote = [{"id": "a", "produto_id": "duplicate"}, {"id": "b", "produto_id": "duplicate"}]
        worker = module.ImageReplacementWorker("token", local, "PRECOCE", "2026", "verao", [], Path("unused"))
        finished = []
        worker.finished.connect(finished.append)
        with patch.object(module, "fetch_products_api", return_value=remote) as fetch, patch.object(module, "replace_existing_images") as replace, patch.object(module, "import_products_file_api") as create:
            worker.run()
        fetch.assert_called_once_with("token", "PRECOCE", "2026", "verao")
        replace.assert_not_called()
        create.assert_not_called()
        self.assertEqual(finished[0]["missing"], 1)
        self.assertEqual(finished[0]["failed"], 1)


if __name__ == "__main__":
    unittest.main()
