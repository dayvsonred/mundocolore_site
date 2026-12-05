from __future__ import annotations

import base64
import hashlib
import json
import mimetypes
import os
import re
import shutil
import sys
import traceback
import unicodedata
from pathlib import Path
from urllib.error import HTTPError, URLError
from urllib.parse import quote, urlencode
from urllib.request import Request, urlopen

from catalog_image_finder import find_latest_price_json, process_catalog_images
from price_extractor import ExtractionError, count_pdf_pages, process_price_pdf, validate_price_pdf
from precoce_catalog_extractor import PricedCatalogResult, process_priced_catalog
from precoce_v1_panel import PrecoceV1Panel, V1_STYLE
from price_image_cleaner import prepare_price_free_image, PriceRemovalError
from unpriced_catalog_extractor import UNPRICED_READER_VERSION, process_unpriced_catalog_images
from product_image_replacement import (
    ImageReplacementError, ReplacementApiNotSupported,
    replace_existing_images, resolve_existing_product,
)


try:
    from PySide6.QtCore import QObject, QSettings, QThread, QTimer, QUrl, Signal, Slot
    from PySide6.QtGui import QDesktopServices
    from PySide6.QtWidgets import (
        QApplication,
        QCheckBox,
        QComboBox,
        QFormLayout,
        QFileDialog,
        QFrame,
        QGridLayout,
        QGroupBox,
        QHBoxLayout,
        QLabel,
        QLineEdit,
        QListWidget,
        QListWidgetItem,
        QMainWindow,
        QMessageBox,
        QPushButton,
        QScrollArea,
        QSpinBox,
        QStackedWidget,
        QTextEdit,
        QVBoxLayout,
        QWidget,
    )
except ImportError as exc:
    raise SystemExit(
        "PySide6 nao esta instalado. Instale com: python -m pip install -r requirements.txt"
    ) from exc


from manual_import_panel import ManualImportDialog


APP_DIR = Path(__file__).resolve().parent
DATA_DIR = APP_DIR.parent
UP_BABY_DIR = DATA_DIR / "UP_BABY"
UP_BABY_BRAND = "UP-BABY"
API_BASE_URL = os.environ.get(
    "MUNDOCOLORE_API_URL",
    "https://b8i4etrh23.execute-api.sa-east-1.amazonaws.com/prod",
).rstrip("/")
LOGIN_BASIC_AUTH = os.environ.get(
    "MUNDOCOLORE_LOGIN_BASIC_AUTH",
    "Basic QVBJX05BTUVfQUNDRVNTOkFQSV9TRUNSRVRfQUNDRVNT",
)
REQUEST_TIMEOUT_SECONDS = 30


class ApiError(RuntimeError):
    pass


def _request_json(path: str, *, method: str, data: bytes | None = None, headers: dict[str, str] | None = None) -> dict:
    request = Request(
        f"{API_BASE_URL}{path}",
        data=data,
        headers=headers or {},
        method=method,
    )
    try:
        with urlopen(request, timeout=REQUEST_TIMEOUT_SECONDS) as response:
            raw_body = response.read().decode("utf-8")
    except HTTPError as exc:
        raw_body = exc.read().decode("utf-8", errors="replace")
        detail = _read_api_error_message(raw_body) or exc.reason
        raise ApiError(f"API retornou {exc.code}: {detail}") from exc
    except URLError as exc:
        raise ApiError(f"Nao foi possivel acessar a API: {exc.reason}") from exc

    try:
        payload = json.loads(raw_body)
    except json.JSONDecodeError as exc:
        raise ApiError("A API retornou JSON invalido.") from exc

    if not isinstance(payload, dict):
        raise ApiError("A API retornou um formato inesperado.")
    return payload


def _read_api_error_message(raw_body: str) -> str:
    try:
        payload = json.loads(raw_body)
    except json.JSONDecodeError:
        return raw_body.strip()
    if isinstance(payload, dict):
        return str(payload.get("message") or payload.get("error") or "").strip()
    return ""


def login_api(username: str, password: str) -> str:
    form_data = urlencode(
        {
            "grant_type": "password",
            "username": username.strip(),
            "password": password,
        }
    ).encode("utf-8")
    payload = _request_json(
        "/login",
        method="POST",
        data=form_data,
        headers={
            "Accept": "application/json",
            "Authorization": LOGIN_BASIC_AUTH,
            "Content-Type": "application/x-www-form-urlencoded",
        },
    )
    token = str(payload.get("token") or payload.get("access_token") or "").strip()
    if not token:
        raise ApiError("O login foi aceito sem retornar token.")
    return token


def fetch_brands_api(token: str) -> list[dict]:
    payload = _request_json(
        "/products/brands",
        method="GET",
        headers={
            "Accept": "application/json",
            "Authorization": f"Bearer {token}",
        },
    )
    brands = payload.get("brands")
    if not isinstance(brands, list):
        raise ApiError("A lista de marcas veio em formato inesperado.")
    return [brand for brand in brands if isinstance(brand, dict)]


def fetch_collections_api(token: str, brand: str = "") -> list[dict]:
    query_values = {"include_pricing_config": "true"}
    if brand:
        query_values["brand"] = brand
    query = urlencode(query_values)
    payload = _request_json(
        f"/products/collections?{query}",
        method="GET",
        headers={
            "Accept": "application/json",
            "Authorization": f"Bearer {token}",
        },
    )
    collections = payload.get("collections")
    if not isinstance(collections, list):
        raise ApiError("A lista de colecoes veio em formato inesperado.")
    return [collection for collection in collections if isinstance(collection, dict)]


def fetch_products_api(
    token: str,
    brand: str,
    year: str,
    collection_slug: str,
) -> list[dict]:
    products: list[dict] = []
    last_key = ""
    seen_keys: set[str] = set()
    while True:
        query_values = {
            "brand": brand,
            "year": year,
            "collection": collection_slug,
            "include_cost": "true",
            "include_inactive": "true",
            "limit": "100",
        }
        if last_key:
            query_values["last_key"] = last_key
        payload = _request_json(
            f"/products?{urlencode(query_values)}",
            method="GET",
            headers={
                "Accept": "application/json",
                "Authorization": f"Bearer {token}",
            },
        )
        page_products = payload.get("products")
        if not isinstance(page_products, list):
            raise ApiError("A lista de produtos veio em formato inesperado.")
        products.extend(product for product in page_products if isinstance(product, dict))

        next_key = str(payload.get("last_evaluated_key") or payload.get("last_key") or "").strip()
        if not next_key or next_key in seen_keys:
            break
        seen_keys.add(next_key)
        last_key = next_key
    return products


def import_products_file_api(
    token: str,
    product_file: Path,
    brand: str,
    year: str,
    collection: str,
    collection_slug: str,
) -> dict:
    payload = {
        "file_name": product_file.name,
        "content_base64": base64.b64encode(product_file.read_bytes()).decode("ascii"),
        "brand": brand,
        "year": year,
        "collection": collection,
        "collection_slug": collection_slug,
    }
    return _request_json(
        "/products/import-file",
        method="POST",
        data=json.dumps(payload).encode("utf-8"),
        headers={
            "Accept": "application/json",
            "Authorization": f"Bearer {token}",
            "Content-Type": "application/json",
        },
    )


def upload_product_image_api(token: str, product_id: str, image_path: Path, *, file_name: str | None = None) -> dict:
    content_type = mimetypes.guess_type(image_path.name)[0] or "application/octet-stream"
    payload = {
        "file_name": file_name or image_path.name,
        "content_base64": base64.b64encode(image_path.read_bytes()).decode("ascii"),
        "content_type": content_type,
    }
    return _request_json(
        f"/products/{quote(product_id, safe='')}/images",
        method="POST",
        data=json.dumps(payload).encode("utf-8"),
        headers={
            "Accept": "application/json",
            "Authorization": f"Bearer {token}",
            "Content-Type": "application/json",
        },
    )


def replace_product_images_api(token: str, product_id: str, image_names: list[str]) -> dict:
    return _request_json(
        f"/products/{quote(product_id, safe='')}/images",
        method="PATCH",
        data=json.dumps({"image_name": image_names[0], "image_names": image_names, "archive_previous": True}).encode("utf-8"),
        headers={"Accept": "application/json", "Authorization": f"Bearer {token}", "Content-Type": "application/json"},
    )


class ImageReplacementWorker(QObject):
    finished = Signal(object)
    failed = Signal(str)
    progress = Signal(str)

    def __init__(self, token: str, products: list[dict], brand: str, year: str, collection_slug: str, source_dirs: list[Path], journal_dir: Path, remove_prices: bool = False, clean_image_dir: Path | None = None):
        super().__init__()
        self.token, self.products = token, products
        self.scope = (brand, year, collection_slug)
        self.source_dirs, self.journal_dir = source_dirs, journal_dir
        self.remove_prices = remove_prices
        self.clean_image_dir = clean_image_dir

    def _prepare_image(self, path: Path) -> Path:
        self.progress.emit(f"Verificando preços em {path.name}…")
        result = prepare_price_free_image(path, self.clean_image_dir)
        self.progress.emit(f"{path.name}: {result.prices_removed} preço(s) removido(s).")
        return result.image_path

    @Slot()
    def run(self):
        try:
            self.progress.emit("Consultando os produtos já cadastrados nesta marca e coleção…")
            remote_products = fetch_products_api(self.token, *self.scope)
            summary = {"replaced": 0, "already_current": 0, "missing": 0, "failed": 0, "uploaded": 0}
            planned = {}
            for local in self.products:
                code = local.get("produto_id") or local.get("codigo") or "sem código"
                try:
                    remote = resolve_existing_product(local, remote_products)
                    if remote is None:
                        summary["missing"] += 1
                        self.progress.emit(f"{code}: não encontrado no site. Nenhum produto será criado.")
                        continue
                    remote_id = str(remote.get("id") or remote.get("UUID"))
                    planned.setdefault(remote_id, []).append((local, remote))
                except ImageReplacementError as exc:
                    summary["failed"] += 1
                    self.progress.emit(f"{code}: {exc}")
            for group in planned.values():
                if len(group) != 1:
                    summary["failed"] += len(group)
                    self.progress.emit(f"{group[0][0].get('produto_id')}: vários registros locais apontam para o mesmo produto; revise antes de substituir.")
                    continue
                local, remote = group[0]
                try:
                    result = replace_existing_images(self.token, local, remote, self.source_dirs, self.journal_dir, upload_image=upload_product_image_api, activate_images=replace_product_images_api, progress=self.progress.emit, prepare_image=self._prepare_image if self.remove_prices else None)
                    summary["already_current" if result.already_current else "replaced"] += 1
                    summary["uploaded"] += result.uploaded_count
                    self.progress.emit(f"{local.get('produto_id')}: imagens já atualizadas." if result.already_current else f"{local.get('produto_id')}: novas imagens ativas; antigas arquivadas. Histórico: {result.journal_path.name}")
                except ReplacementApiNotSupported:
                    raise
                except (ApiError, ImageReplacementError, PriceRemovalError, OSError) as exc:
                    if isinstance(exc, ApiError) and ("401" in str(exc) or "invalid token" in str(exc).lower()):
                        raise
                    summary["failed"] += 1
                    self.progress.emit(f"{local.get('produto_id')}: substituição não concluída: {exc}")
            self.finished.emit(summary)
        except Exception as exc:
            self.failed.emit(str(exc))


class PriceImagePreviewWorker(QObject):
    finished = Signal(object)
    failed = Signal(str)
    progress = Signal(str)

    def __init__(self, images: list[Path], cache_dir: Path):
        super().__init__()
        self.images, self.cache_dir = images, cache_dir

    @Slot()
    def run(self):
        try:
            removed = 0
            for index, path in enumerate(self.images, 1):
                self.progress.emit(f"Preparando prévia sem preço · imagem {index} de {len(self.images)}")
                result = prepare_price_free_image(path, self.cache_dir)
                removed += result.prices_removed
            self.finished.emit({"images": len(self.images), "removed": removed, "directory": self.cache_dir})
        except Exception as exc:
            self.failed.emit(str(exc))


class PriceProcessWorker(QObject):
    finished = Signal(object)
    failed = Signal(str)

    def __init__(self, pdf_path: Path, output_dir: Path, collection: str, start_page: int, end_page: int) -> None:
        super().__init__()
        self.pdf_path = pdf_path
        self.output_dir = output_dir
        self.collection = collection
        self.start_page = start_page
        self.end_page = end_page

    @Slot()
    def run(self) -> None:
        try:
            result = process_price_pdf(
                pdf_path=self.pdf_path,
                output_dir=self.output_dir,
                collection_name=self.collection,
                start_page=self.start_page,
                end_page=self.end_page,
            )
            self.finished.emit(result)
        except Exception as exc:
            detail = f"{exc}\n\n{traceback.format_exc()}"
            self.failed.emit(detail)


class PriceValidationWorker(QObject):
    finished = Signal(object)
    failed = Signal(str)

    def __init__(self, pdf_path: Path, output_dir: Path, collection: str, start_page: int, end_page: int) -> None:
        super().__init__()
        self.pdf_path = pdf_path
        self.output_dir = output_dir
        self.collection = collection
        self.start_page = start_page
        self.end_page = end_page

    @Slot()
    def run(self) -> None:
        try:
            result = validate_price_pdf(
                pdf_path=self.pdf_path,
                output_dir=self.output_dir,
                collection_name=self.collection,
                start_page=self.start_page,
                end_page=self.end_page,
            )
            self.finished.emit(result)
        except Exception as exc:
            detail = f"{exc}\n\n{traceback.format_exc()}"
            self.failed.emit(detail)


class CatalogImageWorker(QObject):
    finished = Signal(object)
    failed = Signal(str)

    def __init__(
        self,
        catalog_pdf_path: Path,
        price_json_path: Path,
        output_dir: Path,
        colors_dir: Path,
        collection: str,
        start_page: int,
        end_page: int,
    ) -> None:
        super().__init__()
        self.catalog_pdf_path = catalog_pdf_path
        self.price_json_path = price_json_path
        self.output_dir = output_dir
        self.colors_dir = colors_dir
        self.collection = collection
        self.start_page = start_page
        self.end_page = end_page

    @Slot()
    def run(self) -> None:
        try:
            result = process_catalog_images(
                catalog_pdf_path=self.catalog_pdf_path,
                price_json_path=self.price_json_path,
                output_dir=self.output_dir,
                colors_dir=self.colors_dir,
                collection_name=self.collection,
                start_page=self.start_page,
                end_page=self.end_page,
            )
            self.finished.emit(result)
        except Exception as exc:
            detail = f"{exc}\n\n{traceback.format_exc()}"
            self.failed.emit(detail)


class PricedCatalogWorker(QObject):
    finished = Signal(object)
    failed = Signal(str)
    progress = Signal(str)

    def __init__(self, pdf_path: Path, output_dir: Path, collection: str, start_page: int, end_page: int, mode: str = "both", session_path: Path | None = None, image_only_scope: tuple | None = None, token: str = "") -> None:
        super().__init__()
        self.args = (pdf_path, output_dir, collection, start_page, end_page)
        self.mode = mode
        self.session_path = session_path
        self.image_only_scope, self.token = image_only_scope, token

    @Slot()
    def run(self) -> None:
        try:
            if self.image_only_scope is not None:
                self.progress.emit("Consultando os produtos já cadastrados para associar as fotos…")
                products = fetch_products_api(self.token, *self.image_only_scope)
                pdf, output, collection, start, end = self.args
                result = process_unpriced_catalog_images(pdf, output, collection, products, start, end, self.progress.emit)
            else:
                result = process_priced_catalog(*self.args, mode=self.mode, session_path=self.session_path, progress=self.progress.emit)
            self.finished.emit(result)
        except Exception as exc:
            self.failed.emit(f"{exc}\n\n{traceback.format_exc()}")


class MainWindow(QMainWindow):
    def __init__(self) -> None:
        super().__init__()
        self.setWindowTitle("Cadastrador Mundo Colore")
        self.resize(1180, 860)
        self.settings = QSettings("Mundo Colore", "Cadastrador")
        self.token = self._read_setting("auth/token")
        self.thread: QThread | None = None
        self.worker: QObject | None = None
        self.brands: list[dict] = []
        self.collections_by_brand: dict[str, list[dict]] = {}
        self.active_brand: dict | None = None
        self.active_brand_label = ""
        self.active_brand_key = ""
        self.active_brand_dir: Path | None = None
        self.active_pending_dir: Path | None = None
        self.active_sent_dir: Path | None = None
        self.active_history_dir: Path | None = None
        self.active_pending_images_dir: Path | None = None
        self.active_sent_images_dir: Path | None = None
        self.active_colors_dir: Path | None = None
        self.active_collection: dict | None = None
        self.collection_contexts: dict[str, dict] = {}
        self.suppress_empty_collection_message = False

        self.stack = QStackedWidget()
        self.setCentralWidget(self.stack)

        self.login_page = self._build_login_page()
        self.home_page = self._build_home_page()
        self.brand_page = self._build_brand_page()
        self.stack.addWidget(self.login_page)
        self.stack.addWidget(self.home_page)
        self.stack.addWidget(self.brand_page)

        self._load_saved_credentials()
        self._ensure_default_dirs()
        self.refresh_collections()
        self._restore_session()

    def _build_login_page(self) -> QWidget:
        page = QWidget()
        outer = QVBoxLayout(page)
        outer.setContentsMargins(32, 32, 32, 32)
        outer.addStretch(1)

        form_box = QGroupBox("Login")
        form_box.setMaximumWidth(420)
        form = QFormLayout(form_box)

        title = QLabel("Cadastrador de Produtos")
        title.setObjectName("Title")
        self.username_input = QLineEdit()
        self.username_input.setPlaceholderText("usuario@email.com")
        self.password_input = QLineEdit()
        self.password_input.setEchoMode(QLineEdit.Password)
        self.password_input.returnPressed.connect(self.login)
        self.login_status = QLabel("Entre para carregar as marcas cadastradas.")
        self.login_status.setWordWrap(True)
        self.login_status.setObjectName("Status")
        self.login_btn = QPushButton("Entrar")
        self.login_btn.clicked.connect(self.login)

        form.addRow(title)
        form.addRow("Usuario", self.username_input)
        form.addRow("Senha", self.password_input)
        form.addRow(self.login_status)
        form.addRow(self.login_btn)

        center = QHBoxLayout()
        center.addStretch(1)
        center.addWidget(form_box)
        center.addStretch(1)
        outer.addLayout(center)
        outer.addStretch(1)
        return page

    def _build_home_page(self) -> QWidget:
        page = QWidget()
        layout = QVBoxLayout(page)
        layout.setContentsMargins(32, 32, 32, 32)
        top = QHBoxLayout()
        title = QLabel("Cadastrador de Produtos")
        title.setObjectName("Title")
        refresh_btn = QPushButton("Atualizar marcas")
        refresh_btn.clicked.connect(self.refresh_brands)
        change_login_btn = QPushButton("Trocar login")
        change_login_btn.clicked.connect(self._show_login)
        top.addWidget(title)
        top.addStretch(1)
        top.addWidget(refresh_btn)
        top.addWidget(change_login_btn)
        subtitle = QLabel("Selecione a marca para preparar os produtos.")
        subtitle.setObjectName("Subtitle")
        self.brands_status = QLabel("")
        self.brands_status.setWordWrap(True)
        self.brands_status.setObjectName("Status")
        layout.addLayout(top)
        layout.addWidget(subtitle)
        layout.addWidget(self.brands_status)

        imports_row = QHBoxLayout()
        danfe_button = QPushButton("Importar DANFE-XML")
        danfe_button.clicked.connect(lambda: self._open_manual_import("xml"))
        orders_button = QPushButton("Cadastrar pedidos por CSV")
        orders_button.clicked.connect(lambda: self._open_manual_import("csv"))
        imports_row.addWidget(danfe_button)
        imports_row.addWidget(orders_button)
        layout.addLayout(imports_row)

        self.brands_grid = QGridLayout()
        self.brands_grid.setSpacing(16)
        layout.addLayout(self.brands_grid)
        layout.addStretch(1)
        return page

    def _open_manual_import(self, kind: str) -> None:
        if not self.token:
            self._show_login()
            return
        collections = [collection for group in self.collections_by_brand.values() for collection in group]
        dialog = ManualImportDialog(self, kind=kind, request_json=_request_json,
            token=self.token, brands=self.brands, collections=collections,
            on_expired=self._show_login)
        dialog.exec()

    def _build_brand_page(self) -> QWidget:
        page = QWidget()
        self.brand_workspace = page
        root = QVBoxLayout(page)
        root.setContentsMargins(24, 24, 24, 24)

        top = QHBoxLayout()
        back = QPushButton("Voltar")
        self.brand_back_btn = back
        back.clicked.connect(lambda: self.stack.setCurrentWidget(self.home_page))
        self.brand_page_title = QLabel("")
        self.brand_page_title.setObjectName("Title")
        top.addWidget(back)
        top.addWidget(self.brand_page_title)
        top.addStretch(1)
        root.addLayout(top)

        self.model_box = QGroupBox("Modelo de cadastramento Precoce")
        model_layout = QVBoxLayout(self.model_box)
        self.model_combo = QComboBox()
        self.model_combo.addItem("default", "default")
        self.model_combo.addItem("V1 - imagem com preco e codigo e descrição", "precoce_v1")
        self.model_description = QLabel()
        self.model_description.setWordWrap(True)
        model_layout.addWidget(self.model_combo)
        model_layout.addWidget(self.model_description)
        root.addWidget(self.model_box)

        content = QHBoxLayout()
        content.setSpacing(18)
        root.addLayout(content, 1)

        collections_box = QGroupBox("Colecoes")
        self.collections_box = collections_box
        collections_layout = QVBoxLayout(collections_box)
        self.collections_list = QListWidget()
        self.collections_list.currentItemChanged.connect(self._collection_changed)
        refresh_btn = QPushButton("Atualizar colecoes da API")
        self.refresh_collections_btn = refresh_btn
        refresh_btn.clicked.connect(self.refresh_collections)
        collections_layout.addWidget(self.collections_list, 1)
        collections_layout.addWidget(refresh_btn)
        content.addWidget(collections_box, 1)

        right_panel = QWidget()
        right = QVBoxLayout(right_panel)
        right.setContentsMargins(0, 0, 0, 0)
        right_scroll = QScrollArea()
        self.brand_scroll = right_scroll
        right_scroll.setWidgetResizable(True)
        right_scroll.setFrameShape(QFrame.NoFrame)
        right_scroll.setWidget(right_panel)
        content.addWidget(right_scroll, 2)

        files_box = QGroupBox("Arquivos da colecao")
        self.files_box = files_box
        files_layout = QVBoxLayout(files_box)
        self.pdfs_list = QListWidget()
        files_layout.addWidget(self.pdfs_list)
        right.addWidget(files_box, 1)

        self.collection_api_info_label = QLabel("")
        self.collection_api_info_label.setWordWrap(True)
        self.collection_api_info_label.setObjectName("Status")
        right.addWidget(self.collection_api_info_label)

        form_box = QGroupBox("PDFs e paginas")
        self.pdf_form_box = form_box
        form = QFormLayout(form_box)
        self.pdf_form = form
        self.price_pdf_combo = QComboBox()
        self.catalog_pdf_combo = QComboBox()
        self.price_pages_label = QLabel("-")
        self.catalog_pages_label = QLabel("-")
        self.price_start = self._page_spinbox()
        self.price_end = self._page_spinbox()
        self.catalog_start = self._page_spinbox()
        self.catalog_end = self._page_spinbox()

        self.price_pdf_combo.currentIndexChanged.connect(self._refresh_page_counts)
        self.catalog_pdf_combo.currentIndexChanged.connect(self._refresh_page_counts)

        form.addRow("Tabela de precos de custo", self.price_pdf_combo)
        form.addRow("Paginas da tabela", self.price_pages_label)
        form.addRow("Pagina inicial tabela", self.price_start)
        form.addRow("Pagina final tabela", self.price_end)
        self.price_separator = QFrame()
        self.price_separator.setFrameShape(QFrame.HLine)
        form.addRow(self.price_separator)
        form.addRow("Catalogo de produtos", self.catalog_pdf_combo)
        form.addRow("Paginas do catalogo", self.catalog_pages_label)
        form.addRow("Pagina inicial catalogo", self.catalog_start)
        form.addRow("Pagina final catalogo", self.catalog_end)
        right.addWidget(form_box)

        self.default_actions = QWidget()
        actions = QHBoxLayout(self.default_actions)
        actions.setContentsMargins(0, 0, 0, 0)
        self.process_price_btn = QPushButton("Processar precos de custo")
        self.process_price_btn.clicked.connect(self.process_price_table)
        self.validate_price_btn = QPushButton("Validar precos de custo")
        self.validate_price_btn.clicked.connect(self.validate_price_table)
        self.catalog_btn = QPushButton("Buscar imagen")
        self.catalog_btn.clicked.connect(self.search_catalog_images)
        actions.addWidget(self.process_price_btn)
        actions.addWidget(self.validate_price_btn)
        actions.addWidget(self.catalog_btn)
        right.addWidget(self.default_actions)

        self.v1_panel = PrecoceV1Panel()
        self.v1_panel.choosePdf.connect(self.choose_v1_pdf)
        self.v1_panel.pdfIndexChanged.connect(self.catalog_pdf_combo.setCurrentIndex)
        self.v1_panel.modeRequested.connect(self.process_priced_catalog)
        self.v1_panel.start.valueChanged.connect(self._v1_range_changed)
        self.v1_panel.end.valueChanged.connect(self._v1_range_changed)
        self.priced_catalog_btn = self.v1_panel.both_btn
        right.insertWidget(0, self.v1_panel)

        site_box = QGroupBox("Cadastro no site")
        self.site_box = site_box
        site_layout = QVBoxLayout(site_box)
        self.v1_send_hint = QLabel("Depois de conferir o resultado, envie os dados dos produtos e, em seguida, as imagens.")
        self.v1_send_hint.setWordWrap(True)
        site_layout.addWidget(self.v1_send_hint)
        self.remove_prices_check = QCheckBox("O PDF tem preços (R$). Remover os preços das fotos ao enviar ou reenviar.")
        self.remove_prices_check.setToolTip("Cria cópias para envio e preserva as fotos originais. Confira a prévia antes de enviar.")
        self.remove_prices_check.toggled.connect(self._price_removal_changed)
        self.v1_panel.remove_prices_check.toggled.connect(self.remove_prices_check.setChecked)
        site_layout.addWidget(self.remove_prices_check)
        self.preview_clean_images_btn = QPushButton("Conferir imagens sem preço")
        self.preview_clean_images_btn.clicked.connect(self.preview_price_free_images)
        site_layout.addWidget(self.preview_clean_images_btn)
        self.site_upload_mode = QComboBox()
        self.site_upload_mode.addItem("Cadastrar produtos e enviar imagens", "register")
        self.site_upload_mode.addItem("Somente substituir imagens de produtos existentes", "replace_images")
        self.site_upload_mode.currentIndexChanged.connect(self._refresh_upload_files)
        site_layout.addWidget(self.site_upload_mode)
        self.site_upload_mode_hint = QLabel()
        self.site_upload_mode_hint.setWordWrap(True)
        site_layout.addWidget(self.site_upload_mode_hint)
        self.pending_products_file_label = QLabel("")
        self.pending_products_file_label.setWordWrap(True)
        self.sent_products_file_label = QLabel("")
        self.sent_products_file_label.setWordWrap(True)
        site_actions = QHBoxLayout()
        refresh_upload_files_btn = QPushButton("Verificar arquivos")
        refresh_upload_files_btn.clicked.connect(self._refresh_upload_files)
        self.upload_products_btn = QPushButton("Enviar dados dos produtos")
        self.upload_products_btn.clicked.connect(self.send_product_file)
        self.upload_images_btn = QPushButton("Enviar imagens")
        self.upload_images_btn.clicked.connect(self.send_product_images)
        site_actions.addWidget(refresh_upload_files_btn)
        site_actions.addWidget(self.upload_products_btn)
        site_actions.addWidget(self.upload_images_btn)
        site_layout.addWidget(self.pending_products_file_label)
        site_layout.addWidget(self.sent_products_file_label)
        site_layout.addLayout(site_actions)
        right.addWidget(site_box)

        products_box = QGroupBox("Produtos cadastrados no site")
        self.site_products_box = products_box
        products_layout = QVBoxLayout(products_box)
        products_top = QHBoxLayout()
        self.site_products_status = QLabel("Selecione uma colecao.")
        self.site_products_status.setWordWrap(True)
        refresh_products_btn = QPushButton("Atualizar produtos")
        refresh_products_btn.clicked.connect(self.refresh_site_products)
        products_top.addWidget(self.site_products_status, 1)
        products_top.addWidget(refresh_products_btn)
        self.site_products_list = QListWidget()
        products_layout.addLayout(products_top)
        products_layout.addWidget(self.site_products_list)
        right.addWidget(products_box, 1)

        log_box = QGroupBox("Resultado")
        self.log_box = log_box
        log_layout = QVBoxLayout(log_box)
        self.log = QTextEdit()
        self.log.setReadOnly(True)
        log_layout.addWidget(self.log)
        right.addWidget(log_box, 1)

        self.model_combo.currentIndexChanged.connect(self._model_changed)
        self.v1_panel.source_mode.currentIndexChanged.connect(self._v1_source_mode_changed)
        self._model_changed()

        return page

    def _price_removal_changed(self, enabled: bool) -> None:
        self.v1_panel.remove_prices_check.blockSignals(True)
        self.v1_panel.remove_prices_check.setChecked(enabled)
        self.v1_panel.remove_prices_check.blockSignals(False)
        if getattr(self, "_price_removal_key", None):
            self.settings.setValue(self._price_removal_key, "true" if enabled else "false")
        self._refresh_upload_files()

    def _load_price_removal_option(self, pdf_path: Path | None) -> None:
        self._price_removal_key = "images/remove_prices/" + hashlib.sha256(str(pdf_path).casefold().encode("utf-8")).hexdigest() if pdf_path else None
        enabled = self._read_setting(self._price_removal_key).lower() == "true" if self._price_removal_key and not self._using_image_only_source() else False
        for check in (self.remove_prices_check, self.v1_panel.remove_prices_check):
            check.blockSignals(True)
            check.setChecked(enabled)
            check.blockSignals(False)

    def _prepared_image_product_file(self) -> Path | None:
        if not self.active_pending_dir or not self.active_sent_dir:
            return None
        if self._is_priced_catalog():
            return self._v1_product_file(self.active_pending_dir) or self._v1_product_file(self.active_sent_dir)
        prefix = self._active_collection_prefix()
        return self._latest_products_file(self.active_pending_dir, prefix) or self._latest_products_file(self.active_sent_dir, prefix)

    def preview_price_free_images(self) -> None:
        if self.thread is not None or not self.remove_prices_check.isChecked():
            return
        source = self._prepared_image_product_file()
        if not source or not self.active_pending_images_dir or not self.active_sent_images_dir:
            QMessageBox.warning(self, "Prepare as imagens", "Extraia as imagens do PDF antes de conferir a versão sem preço.")
            return
        try:
            images = []
            for product in self._read_product_file(source):
                names = product.get("imagem") or product.get("images") or []
                for name in ([names] if isinstance(names, str) else names):
                    basename = Path(str(name)).name
                    path = next((directory / basename for directory in (self.active_pending_images_dir, self.active_sent_images_dir) if (directory / basename).is_file()), None)
                    if path is None:
                        raise ValueError(f"Imagem local não encontrada: {basename}")
                    if path not in images:
                        images.append(path)
            if not images:
                raise ValueError("O arquivo não contém imagens para conferir.")
        except (OSError, ValueError) as exc:
            QMessageBox.warning(self, "Imagens sem preço", str(exc))
            return
        self._set_price_buttons_enabled(False)
        self.thread = QThread()
        self.worker = PriceImagePreviewWorker(images, self.active_pending_dir / "IMAGENS_SEM_PRECO")
        self.worker.moveToThread(self.thread)
        self.thread.started.connect(self.worker.run)
        self.worker.progress.connect(self.statusBar().showMessage)
        self.worker.progress.connect(self.v1_panel.show_progress)
        self.worker.finished.connect(self._price_preview_finished)
        self.worker.failed.connect(self._price_preview_failed)
        self.worker.finished.connect(self.thread.quit)
        self.worker.failed.connect(self.thread.quit)
        self.thread.finished.connect(self.worker.deleteLater)
        self.thread.finished.connect(self.thread.deleteLater)
        self.thread.finished.connect(self._thread_finished)
        self.thread.start()

    @Slot(object)
    def _price_preview_finished(self, result: dict) -> None:
        message = f"{result['images']} imagem(ns) verificadas; {result['removed']} preço(s) removido(s). Confira as cópias antes de enviar."
        self._log(message)
        self.v1_panel.show_progress(message)
        QDesktopServices.openUrl(QUrl.fromLocalFile(str(result["directory"].resolve())))

    @Slot(str)
    def _price_preview_failed(self, detail: str) -> None:
        self._log(f"Não foi possível preparar as imagens sem preço: {detail}")
        self.v1_panel.show_progress("Prévia sem preço não concluída. Confira os detalhes antes de enviar.")
        QMessageBox.warning(self, "Imagens sem preço", detail)

    def _is_precoce(self) -> bool:
        return self._normalized_brand_key(self.active_brand_key) == "PRECOCE"

    def _is_priced_catalog(self) -> bool:
        return self._is_precoce() and self.model_combo.currentData() == "precoce_v1"

    def _using_image_only_source(self) -> bool:
        return self._is_priced_catalog() and self.v1_panel.source_mode.currentData() == "images_only"

    def _v1_source_mode_changed(self) -> None:
        self.v1_panel.reset_result()
        if self._using_image_only_source():
            self.remove_prices_check.setChecked(False)
            self.site_upload_mode.setCurrentIndex(1)
        self.site_upload_mode.setEnabled(self.thread is None and not self._using_image_only_source())
        self._restore_v1_reading()
        self._refresh_upload_files()

    def _model_changed(self) -> None:
        v1 = self._is_priced_catalog()
        self.model_box.setVisible(self._is_precoce())
        self.model_description.setText(
            "V1: use um unico PDF com fotos, CODIGO, CODIGO B, TAMANHO, DESCRICAO e PREÇO CUSTO. "
            "Paginas ilustrativas sao ignoradas; registros incompletos ficam na planilha de revisao."
            if v1 else
            "default: primeiro processe uma tabela de precos e produtos; depois use um PDF do catalogo "
            "onde estao as imagens desses produtos."
        )
        for widget in (self.price_pdf_combo, self.price_pages_label, self.price_start, self.price_end, self.price_separator):
            self.pdf_form.setRowVisible(widget, not v1)
        for button in (self.process_price_btn, self.validate_price_btn, self.catalog_btn):
            button.setVisible(not v1)
        self.priced_catalog_btn.setVisible(v1)
        self.v1_panel.setVisible(v1)
        self.v1_send_hint.setVisible(v1)
        for widget in (self.files_box, self.pdf_form_box, self.default_actions, self.site_products_box, self.log_box, self.collection_api_info_label):
            widget.setVisible(not v1)
        self.site_box.setTitle("4. Envie para o site" if v1 else "Cadastro no site")
        self.collections_box.setMaximumWidth(250 if v1 else 16777215)
        self.brand_workspace.setObjectName("PrecoceV1Brand" if v1 else "")
        self.brand_workspace.setStyleSheet(V1_STYLE if v1 else "")
        self.model_description.setVisible(not v1)
        self._sync_v1_pdf()
        if self._using_image_only_source():
            self.site_upload_mode.setCurrentIndex(1)
            self.site_upload_mode.setEnabled(False)
        if not v1 and self.thread is None:
            self._set_upload_buttons_enabled(True)
        if hasattr(self, "pending_products_file_label"):
            self._refresh_upload_files()

    def process_priced_catalog(self, mode: str = "both") -> None:
        if not self._is_priced_catalog() or self.thread is not None:
            return
        self._sync_v1_pdf()
        context = self._active_collection_context()
        pdf_path = self.catalog_pdf_combo.currentData()
        if not context or not pdf_path or not self.active_pending_dir:
            QMessageBox.warning(self, "Dados incompletos", "Selecione a colecao e o PDF do catalogo V1.")
            return
        start, end = self.v1_panel.start.value(), self.v1_panel.end.value()
        if end < start:
            QMessageBox.warning(self, "Paginas invalidas", "A pagina final deve ser maior ou igual a inicial.")
            return
        session_path = self.v1_panel.session_path
        only_images = self._using_image_only_source()
        if only_images and mode != "images":
            return
        if mode == "images" and session_path is None and not only_images:
            QMessageBox.warning(self, "Leia os produtos primeiro", "Use Ler produtos antes de extrair as imagens deste PDF.")
            return
        if mode != "images" or only_images:
            self.v1_panel.reset_result()
        self._set_price_buttons_enabled(False)
        self.v1_panel.show_progress("Preparando a leitura do catálogo…")
        self.statusBar().showMessage("Preparando a leitura do catálogo…")
        QTimer.singleShot(0, lambda: self.brand_scroll.ensureWidgetVisible(self.v1_panel.status, 0, 30))
        self._log(f"Precoce V1 ({mode}): {Path(pdf_path).name}, paginas {start}-{end}.")
        self.thread = QThread()
        data = context["data"]
        scope = (self.active_brand_key, str(data.get("year") or ""), str(data.get("slug") or data.get("name") or "")) if only_images else None
        self.worker = PricedCatalogWorker(Path(pdf_path), self.active_pending_dir, context["directory_name"], start, end, mode, session_path, scope, self.token)
        self.worker.moveToThread(self.thread)
        self.thread.started.connect(self.worker.run)
        self.worker.finished.connect(self._priced_catalog_finished)
        self.worker.failed.connect(self._priced_catalog_failed)
        self.worker.progress.connect(self.v1_panel.show_progress)
        self.worker.progress.connect(self.statusBar().showMessage)
        self.worker.finished.connect(self.thread.quit)
        self.worker.failed.connect(self.thread.quit)
        self.thread.finished.connect(self.worker.deleteLater)
        self.thread.finished.connect(self.thread.deleteLater)
        self.thread.finished.connect(self._thread_finished)
        self.thread.start()

    @Slot(object)
    def _priced_catalog_finished(self, result: object) -> None:
        self._log(f"V1: {len(result.records)} produto(s) prontos; {result.review_count} registro(s) para revisar.")
        self._log(f"Paginas ilustrativas ignoradas: {result.ignored_pages}")
        self._log(f"Conferencia Excel: {result.excel_path}")
        self._log(f"Relatorio JSON: {result.report_json_path}")
        for warning in result.warnings:
            self._log(warning)
        self.v1_panel.show_result(result)
        if result.output_json_path:
            # Keep V1 review reports beside their import file for easy inspection.
            self._log(f"JSON para envio: {result.output_json_path}")
            self._refresh_upload_files()
        else:
            self._log("Leitura dos produtos salva. Extraia as imagens para preparar o envio." if result.records else "Nenhum produto aprovado. Confira a planilha de revisao.")
        self._refresh_upload_files()

    @Slot(str)
    def _priced_catalog_failed(self, detail: str) -> None:
        self.v1_panel.show_progress("A leitura não foi concluída. Confira o erro e tente novamente.")
        if not self._handle_expired_session(ApiError(detail)):
            self._price_process_failed(detail)

    def choose_v1_pdf(self) -> None:
        context = self._active_collection_context()
        if not context:
            QMessageBox.warning(self, "Escolha a coleção", "Selecione a coleção antes de escolher o catálogo.")
            return
        filename, _ = QFileDialog.getOpenFileName(self, "Selecionar catálogo Precoce V1", str(context["path"]), "Catálogo PDF (*.pdf *.PDF)")
        if not filename:
            return
        path = Path(filename).resolve()
        try:
            count_pdf_pages(path)
        except Exception as exc:
            QMessageBox.warning(self, "PDF inválido", str(exc))
            return
        index = next((i for i in range(self.catalog_pdf_combo.count()) if Path(self.catalog_pdf_combo.itemData(i)).resolve() == path), -1)
        if index < 0:
            self.catalog_pdf_combo.addItem(path.name, path)
            index = self.catalog_pdf_combo.count() - 1
        self.catalog_pdf_combo.setCurrentIndex(index)
        self._sync_v1_pdf()

    def _sync_v1_pdf(self) -> None:
        if not hasattr(self, "v1_panel"):
            return
        panel = self.v1_panel
        panel.pdf_combo.blockSignals(True)
        panel.pdf_combo.clear()
        for index in range(self.catalog_pdf_combo.count()):
            panel.pdf_combo.addItem(self.catalog_pdf_combo.itemText(index), self.catalog_pdf_combo.itemData(index))
        panel.pdf_combo.setCurrentIndex(self.catalog_pdf_combo.currentIndex())
        panel.pdf_combo.blockSignals(False)
        value = self.catalog_pdf_combo.currentData()
        path = Path(value).resolve() if value else None
        try:
            signature = (path.stat().st_size, path.stat().st_mtime_ns) if path else None
        except OSError:
            signature = None
        if path == panel.source_path and signature == getattr(panel, "source_signature", None):
            return
        panel.source_path = path
        self._load_price_removal_option(path)
        panel.source_signature = signature
        panel.pdf_combo.setToolTip(str(path or ""))
        panel.reset_result()
        pages = 1
        try:
            if path:
                pages = count_pdf_pages(path)
                panel.pages_label.setText(f"{pages} página(s)")
                panel.pdf_hint.setText("O arquivo permanece na pasta original. Leia o catálogo inteiro ou ajuste as páginas abaixo.")
            else:
                panel.pages_label.setText("Nenhum arquivo carregado")
        except Exception as exc:
            panel.source_path = None
            panel.pages_label.setText("PDF indisponível")
            panel.status.setText(str(exc))
        for spin, value in ((panel.start, 1), (panel.end, pages)):
            spin.blockSignals(True)
            spin.setMaximum(max(1, pages))
            spin.setValue(value)
            spin.blockSignals(False)
        self._restore_v1_reading()
        panel.update_buttons()
        if hasattr(self, "pending_products_file_label"):
            self._refresh_upload_files()

    def _v1_range_changed(self) -> None:
        self.v1_panel.reset_result()
        self._restore_v1_reading()
        self._refresh_upload_files()

    def _restore_v1_reading(self) -> None:
        panel = self.v1_panel
        context = self._active_collection_context()
        if not panel.source_path or not context or not self.active_pending_dir:
            return
        try:
            stat = panel.source_path.stat()
            sessions = sorted(self.active_pending_dir.glob(f"{context['directory_name']}_v1_sessao_*.json"), key=lambda p: p.stat().st_mtime, reverse=True)
            for saved in sessions:
                session = json.loads(saved.read_text(encoding="utf-8"))
                if session.get("source_mode", "priced") != self.v1_panel.source_mode.currentData():
                    continue
                if session.get("source_mode") == "images_only" and session.get("image_reader_version", 0) != UNPRICED_READER_VERSION:
                    continue
                identity = session["pdf"]
                if session.get("version") != 1 or Path(identity["path"]) != panel.source_path or identity["size"] != stat.st_size or identity["mtime_ns"] != stat.st_mtime_ns:
                    continue
                if (session["start_page"], session["end_page"]) != (panel.start.value(), panel.end.value()):
                    continue
                report = session["report"]
                result = PricedCatalogResult(session["records"], None, Path(session["report_json_path"]), Path(session["excel_path"]), self.active_pending_dir / "IMAGEMS", len(report["revisar"]), report["paginas_ignoradas"], report["avisos"], "images_only" if session.get("source_mode") == "images_only" else "both" if session.get("output_json_path") else "products", Path(session["data_json_path"]), saved)
                panel.show_result(result)
                break
        except (OSError, ValueError, KeyError, TypeError):
            panel.reset_result()

    def _page_spinbox(self) -> QSpinBox:
        spin = QSpinBox()
        spin.setRange(1, 9999)
        spin.setValue(1)
        return spin

    def _add_separator(self, form: QFormLayout) -> None:
        line = QFrame()
        line.setFrameShape(QFrame.HLine)
        line.setFrameShadow(QFrame.Sunken)
        form.addRow(line)

    def _ensure_default_dirs(self) -> None:
        self._ensure_brand_workspace(UP_BABY_DIR)

    def _read_setting(self, key: str) -> str:
        value = self.settings.value(key, "")
        return "" if value is None else str(value)

    def _load_saved_credentials(self) -> None:
        self.username_input.setText(self._read_setting("auth/username"))
        self.password_input.setText(self._read_setting("auth/password"))

    def _restore_session(self) -> None:
        if self.token:
            self.stack.setCurrentWidget(self.home_page)
            self.refresh_brands()
            return

        username = self.username_input.text().strip()
        password = self.password_input.text()
        if username and password:
            self._authenticate(username, password, quiet=True)
            return

        self.stack.setCurrentWidget(self.login_page)

    def login(self) -> None:
        self._authenticate(self.username_input.text().strip(), self.password_input.text())

    def _authenticate(self, username: str, password: str, *, quiet: bool = False) -> None:
        if not username or not password:
            self.stack.setCurrentWidget(self.login_page)
            self.login_status.setText("Informe usuario e senha.")
            if not quiet:
                QMessageBox.warning(self, "Login", "Informe usuario e senha.")
            return

        self.login_btn.setEnabled(False)
        self.login_status.setText("Validando login...")
        QApplication.processEvents()
        try:
            self.token = login_api(username, password)
        except ApiError as exc:
            self.token = ""
            self.settings.remove("auth/token")
            self.stack.setCurrentWidget(self.login_page)
            self.login_status.setText(str(exc))
            if not quiet:
                QMessageBox.warning(self, "Login", str(exc))
            return
        finally:
            self.login_btn.setEnabled(True)

        self.settings.setValue("auth/username", username)
        self.settings.setValue("auth/password", password)
        self.settings.setValue("auth/token", self.token)
        self.stack.setCurrentWidget(self.home_page)
        self.refresh_brands()

    def refresh_brands(self) -> None:
        if not self.token:
            self._show_login()
            return

        self.brands_status.setText("Carregando marcas e colecoes do sistema...")
        QApplication.processEvents()
        try:
            brands = fetch_brands_api(self.token)
            collections = fetch_collections_api(self.token)
        except ApiError as exc:
            self.brands = []
            self.collections_by_brand.clear()
            self._set_brand_buttons([])
            if self._handle_expired_session(exc):
                return
            self.brands_status.setText(f"Nao foi possivel carregar marcas e colecoes: {exc}")
            QMessageBox.warning(self, "Marcas e colecoes", str(exc))
            return

        self.brands = brands
        self.collections_by_brand = {}
        for brand in brands:
            self.collections_by_brand[self._normalized_brand_key(self._brand_key(brand))] = []
        for collection in collections:
            collection_brand = str(collection.get("brand_key") or collection.get("brand") or "").strip()
            key = self._normalized_brand_key(collection_brand)
            self.collections_by_brand.setdefault(key, []).append(collection)

        try:
            created_brands, created_collections = self._sync_all_brand_workspaces()
        except OSError as exc:
            self.brands_status.setText(f"Marcas carregadas, mas falhou ao criar as pastas: {exc}")
            QMessageBox.warning(self, "Pastas locais", str(exc))
            return

        self._set_brand_buttons(brands)
        if brands:
            self.brands_status.setText(
                f"{len(brands)} marca(s) e {len(collections)} colecao(oes) carregadas da API. "
                f"{created_brands} pasta(s) de marca e {created_collections} pasta(s) de colecao criadas."
            )
        else:
            self.brands_status.setText("Nenhuma marca cadastrada foi retornada pelo sistema.")

    def _set_brand_buttons(self, brands: list[dict]) -> None:
        while self.brands_grid.count():
            item = self.brands_grid.takeAt(0)
            widget = item.widget()
            if widget:
                widget.deleteLater()

        brand_buttons: list[tuple[str, dict]] = []
        seen_keys: set[str] = set()
        for brand in brands:
            label = self._brand_label(brand)
            key = self._normalized_brand_key(self._brand_key(brand))
            if not label or not key or key in seen_keys:
                continue
            seen_keys.add(key)
            brand_buttons.append((label, dict(brand)))

        for idx, (label, brand) in enumerate(brand_buttons):
            button = QPushButton(label)
            button.setMinimumHeight(88)
            button.setObjectName("BrandButton")
            button.clicked.connect(
                lambda _checked=False, brand_data=brand: self._open_brand_page(brand_data)
            )
            self.brands_grid.addWidget(button, idx // 2, idx % 2)

    def _brand_label(self, brand: dict) -> str:
        return str(brand.get("name") or brand.get("brand") or brand.get("brand_key") or "").strip()

    def _brand_key(self, brand: dict) -> str:
        return str(
            brand.get("slug")
            or brand.get("brand_key")
            or brand.get("brand")
            or brand.get("name")
            or ""
        ).strip()

    def _brand_directory_name(self, brand_key: str) -> str:
        ascii_key = (
            unicodedata.normalize("NFKD", brand_key)
            .encode("ascii", "ignore")
            .decode("ascii")
        )
        return re.sub(r"[^A-Za-z0-9_-]+", "-", ascii_key).strip("-_").upper()

    def _collection_directory_name(self, collection: dict) -> str:
        year = self._brand_directory_name(str(collection.get("year") or "").strip())
        collection_slug = str(
            collection.get("slug")
            or collection.get("collection")
            or collection.get("name")
            or ""
        ).strip()
        safe_slug = self._brand_directory_name(collection_slug)
        if not safe_slug:
            return ""
        if year and safe_slug != year and not safe_slug.startswith(f"{year}-"):
            return f"{year}-{safe_slug}"
        return safe_slug

    def _collection_label(self, collection: dict) -> str:
        name = str(
            collection.get("name")
            or collection.get("collection")
            or collection.get("slug")
            or ""
        ).strip()
        year = str(collection.get("year") or "").strip()
        if year and name and not name.upper().startswith(year.upper()):
            return f"{year} - {name}"
        return name or year or "Colecao sem nome"

    def _is_up_baby_brand(self, brand: str) -> bool:
        normalized = brand.upper().replace("_", "-").replace(" ", "-")
        return normalized == UP_BABY_BRAND

    def _normalized_brand_key(self, brand: str) -> str:
        return self._brand_directory_name(brand).replace("_", "-")

    def _brand_directory(self, brand_key: str) -> Path:
        if self._is_up_baby_brand(brand_key):
            return UP_BABY_DIR
        return DATA_DIR / self._brand_directory_name(brand_key)

    def _collection_directory(self, brand_dir: Path, collection: dict) -> Path:
        return brand_dir / self._collection_directory_name(collection)

    def _ensure_brand_workspace(self, brand_dir: Path) -> bool:
        brand_created = not brand_dir.is_dir()
        pending_dir = brand_dir / "1_PRODUTOS_PARA_CADASTRA"
        sent_dir = brand_dir / "1_PRODUTOS_ENVIADOS"
        history_dir = brand_dir / "1_PRODUTOS_HISTORICO"
        colors_dir = brand_dir / "CORES"
        for directory in (
            brand_dir,
            pending_dir,
            sent_dir,
            history_dir,
            colors_dir,
            pending_dir / "IMAGEMS",
            sent_dir / "IMAGEMS",
        ):
            directory.mkdir(parents=True, exist_ok=True)
        return brand_created

    def _sync_all_brand_workspaces(self) -> tuple[int, int]:
        created_brands = 0
        created_collections = 0
        for brand in self.brands:
            brand_key = self._brand_key(brand)
            if not brand_key:
                continue
            brand_dir = self._brand_directory(brand_key)
            if self._ensure_brand_workspace(brand_dir):
                created_brands += 1
            for collection in self.collections_by_brand.get(self._normalized_brand_key(brand_key), []):
                directory_name = self._collection_directory_name(collection)
                if not directory_name:
                    continue
                collection_dir = brand_dir / directory_name
                if not collection_dir.is_dir():
                    created_collections += 1
                collection_dir.mkdir(parents=True, exist_ok=True)
        return created_brands, created_collections

    def _activate_brand(self, brand: dict) -> None:
        self.active_brand = dict(brand)
        self.active_brand_label = self._brand_label(brand)
        self.active_brand_key = self._brand_key(brand)
        self.active_brand_dir = self._brand_directory(self.active_brand_key)
        self._ensure_brand_workspace(self.active_brand_dir)
        self.active_pending_dir = self.active_brand_dir / "1_PRODUTOS_PARA_CADASTRA"
        self.active_sent_dir = self.active_brand_dir / "1_PRODUTOS_ENVIADOS"
        self.active_history_dir = self.active_brand_dir / "1_PRODUTOS_HISTORICO"
        self.active_colors_dir = self.active_brand_dir / "CORES"
        self.active_pending_images_dir = self.active_pending_dir / "IMAGEMS"
        self.active_sent_images_dir = self.active_sent_dir / "IMAGEMS"

    def _open_brand_page(self, brand: dict) -> None:
        self._activate_brand(brand)
        self.model_combo.setCurrentIndex(0)
        self._model_changed()
        self.brand_page_title.setText(self.active_brand_label)
        self.stack.setCurrentWidget(self.brand_page)
        collections = self.collections_by_brand.get(self._normalized_brand_key(self.active_brand_key), [])
        self.suppress_empty_collection_message = True
        try:
            self._populate_active_collections(collections)
        finally:
            self.suppress_empty_collection_message = False
        self._show_brand_workspace_message(collections)
        self._show_active_empty_collection_message()

    def _show_login(self) -> None:
        self.token = ""
        self.settings.remove("auth/token")
        self.login_status.setText("Entre para carregar as marcas cadastradas.")
        self.stack.setCurrentWidget(self.login_page)
        self.username_input.setFocus()

    def _handle_expired_session(self, exc: Exception) -> bool:
        if "401" not in str(exc) and "invalid token" not in str(exc).lower():
            return False
        self.token = ""
        self.settings.remove("auth/token")
        self.login_status.setText("A sessao expirou. Clique em Entrar para renovar o acesso.")
        self.stack.setCurrentWidget(self.login_page)
        self.username_input.setFocus()
        return True

    def _refresh_upload_files(self) -> None:
        replacing = self._is_replacing_images()
        cleaning = self.remove_prices_check.isChecked()
        self.preview_clean_images_btn.setEnabled(cleaning and self.thread is None and self._prepared_image_product_file() is not None)
        self.v1_send_hint.setText("Envie as novas fotos para substituir as imagens dos produtos já cadastrados no site." if replacing else "Depois de conferir o resultado, envie os dados dos produtos e, em seguida, as imagens.")
        self.upload_images_btn.setText("Substituir imagens no site" if replacing else "Enviar imagens sem preço" if cleaning else "Enviar imagens")
        object_name = "V1Primary" if replacing and self._is_priced_catalog() else ""
        if self.upload_images_btn.objectName() != object_name:
            self.upload_images_btn.setObjectName(object_name)
            self.upload_images_btn.style().unpolish(self.upload_images_btn)
            self.upload_images_btn.style().polish(self.upload_images_btn)
        self.upload_products_btn.setVisible(not replacing)
        self.site_upload_mode_hint.setText(
            "Busca pelo código e grade na marca e coleção selecionadas. As imagens antigas só deixam de aparecer após o envio das novas. Preços e dados cadastrais não são reenviados."
            if replacing else "Envie primeiro os dados dos produtos e depois suas imagens."
        )
        if not self.active_pending_dir or not self.active_sent_dir:
            if self._is_priced_catalog():
                self.pending_products_file_label.setText("Selecione uma coleção e prepare os produtos e as imagens.")
                self.sent_products_file_label.setText("Nada é enviado automaticamente durante a leitura do PDF.")
                self.upload_products_btn.setEnabled(False)
                self.upload_images_btn.setEnabled(False)
            return
        prefix = self._active_collection_prefix()
        pending_file = self._v1_product_file(self.active_pending_dir) if self._is_priced_catalog() else self._latest_products_file(self.active_pending_dir, prefix)
        sent_file = self._v1_product_file(self.active_sent_dir) if self._is_priced_catalog() else self._latest_products_file(self.active_sent_dir, prefix)
        if replacing:
            source = pending_file or sent_file
            self.pending_products_file_label.setText("Novas imagens preparadas para os produtos desta coleção." if source else "Prepare os produtos e suas novas imagens para substituir.")
            self.pending_products_file_label.setToolTip(str(source or ""))
            self.sent_products_file_label.setText("Somente produtos já existentes serão atualizados. Os arquivos antigos serão preservados e ficarão inativos.")
            idle = self.thread is None and not self.v1_panel.busy
            self.upload_products_btn.setEnabled(False)
            self.upload_images_btn.setEnabled(idle and source is not None)
            return
        if self._is_priced_catalog():
            self.pending_products_file_label.setText("Produtos e imagens preparados para enviar." if pending_file else "Prepare os produtos e as imagens para liberar o envio.")
            self.sent_products_file_label.setText("Dados dos produtos enviados. Você já pode enviar as imagens." if sent_file else "Nada é enviado automaticamente durante a leitura do PDF.")
            self.pending_products_file_label.setToolTip(str(pending_file or ""))
            self.sent_products_file_label.setToolTip(str(sent_file or ""))
            idle = self.thread is None and not self.v1_panel.busy
            self.upload_products_btn.setEnabled(idle and pending_file is not None)
            self.upload_images_btn.setEnabled(idle and sent_file is not None)
            return
        if pending_file:
            self.pending_products_file_label.setText(f"Arquivo pronto para enviar dados: {pending_file.name}")
        else:
            self.pending_products_file_label.setText("Arquivo pronto para enviar dados: nenhum JSON com imagens encontrado.")
        if sent_file:
            self.sent_products_file_label.setText(f"Arquivo para envio de imagens: {sent_file.name}")
        else:
            self.sent_products_file_label.setText("Arquivo para envio de imagens: envie primeiro os dados dos produtos.")

    def _v1_product_file(self, directory: Path) -> Path | None:
        if not self.v1_panel.session_path:
            return None
        try:
            session = json.loads(self.v1_panel.session_path.read_text(encoding="utf-8"))
            output = session.get("output_json_path")
            if not output:
                return None
            candidate = directory / Path(output).name
            return candidate if candidate.is_file() else None
        except (OSError, ValueError):
            return None

    def send_product_file(self) -> None:
        if self._is_replacing_images():
            return
        if not self.token:
            self._show_login()
            return

        context = self._active_collection_context()
        if not context or not self.active_pending_dir or not self.active_sent_dir:
            QMessageBox.warning(self, "Colecao", "Selecione uma colecao cadastrada na API.")
            return

        product_file = self._v1_product_file(self.active_pending_dir) if self._is_priced_catalog() else self._latest_products_file(self.active_pending_dir, context["directory_name"])
        if not product_file:
            QMessageBox.warning(
                self,
                "Arquivo de produtos",
                "Nenhum JSON com dados e imagens foi encontrado na pasta de produtos para cadastrar.",
            )
            self._refresh_upload_files()
            return

        try:
            if any(product.get("somente_imagens") for product in self._read_product_file(product_file)):
                QMessageBox.warning(self, "Arquivo somente de imagens", "Use Substituir imagens. Este arquivo não pode reenviar dados ou preços dos produtos.")
                return
        except (OSError, ValueError) as exc:
            QMessageBox.warning(self, "Arquivo de produtos", str(exc))
            return

        collection_data = context["data"]
        year = str(collection_data.get("year") or "").strip()
        collection = str(collection_data.get("name") or collection_data.get("slug") or "").strip()
        collection_slug = str(collection_data.get("slug") or collection).strip()

        self._set_upload_buttons_enabled(False)
        self._log(f"Enviando dados dos produtos: {product_file.name}.")
        QApplication.processEvents()
        try:
            response = import_products_file_api(
                self.token,
                product_file,
                self.active_brand_key,
                year,
                collection,
                collection_slug,
            )
            sent_file = self._move_file_to_dir(product_file, self.active_sent_dir)
        except (ApiError, OSError) as exc:
            self._log(f"Falha ao enviar dados dos produtos: {exc}")
            if isinstance(exc, ApiError) and self._handle_expired_session(exc):
                return
            QMessageBox.critical(self, "Envio de produtos", str(exc))
            return
        finally:
            self._set_upload_buttons_enabled(True)

        imported_count = int(response.get("imported_count") or 0)
        self._log(f"Produtos enviados: {imported_count}.")
        self._log(f"Arquivo movido para enviados: {sent_file}")
        self._refresh_upload_files()
        self.refresh_site_products()
        QMessageBox.information(self, "Envio de produtos", f"{imported_count} produto(s) enviado(s).")

    def send_product_images(self) -> None:
        if self._is_replacing_images():
            self.replace_existing_product_images()
            return
        if not self.token:
            self._show_login()
            return

        context = self._active_collection_context()
        if (
            not context
            or not self.active_sent_dir
            or not self.active_pending_images_dir
            or not self.active_sent_images_dir
        ):
            QMessageBox.warning(self, "Colecao", "Selecione uma colecao cadastrada na API.")
            return

        product_file = self._v1_product_file(self.active_sent_dir) if self._is_priced_catalog() else self._latest_products_file(self.active_sent_dir, context["directory_name"])
        if not product_file:
            QMessageBox.warning(
                self,
                "Arquivo enviado",
                "Envie os dados dos produtos antes de enviar as imagens.",
            )
            self._refresh_upload_files()
            return

        if self.remove_prices_check.isChecked():
            self.replace_existing_product_images(source_file=product_file)
            return

        try:
            products = self._read_product_file(product_file)
        except (OSError, json.JSONDecodeError, ValueError) as exc:
            QMessageBox.critical(self, "Arquivo enviado", f"Nao foi possivel ler {product_file.name}: {exc}")
            return

        sent_count = 0
        skipped_count = 0
        failed_count = 0
        self._set_upload_buttons_enabled(False)
        self._log(f"Enviando imagens listadas em: {product_file.name}.")
        try:
            for product in products:
                product_id = str(product.get("UUID") or product.get("id") or "").strip()
                image_names = product.get("imagem") or product.get("images") or []
                if isinstance(image_names, str):
                    image_names = [image_names]
                if not product_id or not isinstance(image_names, list):
                    failed_count += len(image_names) if isinstance(image_names, list) else 1
                    continue

                for image_name in image_names:
                    file_name = Path(str(image_name)).name
                    source_image = self.active_pending_images_dir / file_name
                    sent_image = self.active_sent_images_dir / file_name
                    if sent_image.exists():
                        skipped_count += 1
                        continue
                    if not source_image.exists():
                        failed_count += 1
                        self._log(f"Imagem nao encontrada para {product_id}: {source_image}")
                        continue

                    QApplication.processEvents()
                    try:
                        upload_product_image_api(self.token, product_id, source_image)
                        moved_image = self._move_file_to_dir(source_image, self.active_sent_images_dir)
                    except (ApiError, OSError) as exc:
                        failed_count += 1
                        self._log(f"Falha ao enviar {source_image.name} do produto {product_id}: {exc}")
                        if isinstance(exc, ApiError) and self._handle_expired_session(exc):
                            return
                        continue

                    sent_count += 1
                    self._log(f"Imagem enviada e movida: {moved_image.name}")
        finally:
            self._set_upload_buttons_enabled(True)

        self._refresh_upload_files()
        self.refresh_site_products()
        summary = f"{sent_count} imagem(ns) enviada(s), {skipped_count} ja enviada(s), {failed_count} com falha."
        if failed_count:
            QMessageBox.warning(self, "Envio de imagens", summary)
        else:
            QMessageBox.information(self, "Envio de imagens", summary)

    def _is_replacing_images(self) -> bool:
        return self.site_upload_mode.currentData() == "replace_images" or self._using_image_only_source()

    def replace_existing_product_images(self, source_file: Path | None = None) -> None:
        if not self.token:
            self._show_login()
            return
        if self.thread is not None:
            return
        context = self._active_collection_context()
        if not context or not self.active_pending_dir or not self.active_sent_dir or not self.active_history_dir or not self.active_pending_images_dir or not self.active_sent_images_dir:
            QMessageBox.warning(self, "Escolha a coleção", "Selecione a marca e a coleção dos produtos existentes.")
            return
        prefix = context["directory_name"]
        if source_file is not None:
            source = source_file
        elif self._is_priced_catalog():
            source = self._v1_product_file(self.active_pending_dir) or self._v1_product_file(self.active_sent_dir)
        else:
            source = self._latest_products_file(self.active_pending_dir, prefix) or self._latest_products_file(self.active_sent_dir, prefix)
        if not source:
            QMessageBox.warning(self, "Prepare as imagens", "Gere o arquivo com os produtos e suas novas imagens antes de substituir.")
            return
        try:
            products = self._read_product_file(source)
        except (OSError, ValueError) as exc:
            QMessageBox.warning(self, "Arquivo de produtos", str(exc))
            return
        data = context["data"]
        self._set_price_buttons_enabled(False)
        self._log(f"Substituindo somente imagens dos produtos existentes. Arquivo: {source.name}")
        self.thread = QThread()
        self.worker = ImageReplacementWorker(self.token, products, self.active_brand_key, str(data.get("year") or ""), str(data.get("slug") or data.get("name") or ""), [self.active_pending_images_dir, self.active_sent_images_dir], self.active_history_dir / "SUBSTITUICOES_IMAGENS", self.remove_prices_check.isChecked(), self.active_pending_dir / "IMAGENS_SEM_PRECO")
        self.worker.moveToThread(self.thread)
        self.thread.started.connect(self.worker.run)
        self.worker.progress.connect(self._log)
        self.worker.progress.connect(self.statusBar().showMessage)
        if self._is_priced_catalog():
            self.worker.progress.connect(self.v1_panel.show_progress)
        self.worker.finished.connect(self._image_replacement_finished)
        self.worker.failed.connect(self._image_replacement_failed)
        self.worker.finished.connect(self.thread.quit)
        self.worker.failed.connect(self.thread.quit)
        self.thread.finished.connect(self.worker.deleteLater)
        self.thread.finished.connect(self.thread.deleteLater)
        self.thread.finished.connect(self._thread_finished)
        self.thread.start()

    @Slot(object)
    def _image_replacement_finished(self, summary: dict) -> None:
        message = (
            f"{summary['replaced']} produto(s) com imagens substituídas.\n"
            f"{summary['already_current']} já atualizado(s).\n"
            f"{summary['missing']} não encontrado(s) no site.\n"
            f"{summary['failed']} com pendências.\n"
            f"{summary['uploaded']} foto(s) nova(s) enviada(s)."
        )
        self._log(message)
        if self._is_priced_catalog():
            self.v1_panel.show_progress(f"{summary['replaced']} produto(s) com fotos substituídas; {summary['failed']} pendência(s); {summary['missing']} não encontrado(s).")
        self.statusBar().showMessage("Substituição de imagens concluída.", 10000)
        self.refresh_site_products()
        if summary["failed"] or summary["missing"]:
            QMessageBox.warning(self, "Substituição de imagens", message)
        else:
            QMessageBox.information(self, "Substituição de imagens", message)

    @Slot(str)
    def _image_replacement_failed(self, detail: str) -> None:
        self._log(f"Substituição de imagens não concluída: {detail}")
        if self._is_priced_catalog():
            self.v1_panel.show_progress("Substituição não concluída. Confira os detalhes da operação.")
        if not self._handle_expired_session(ApiError(detail)):
            QMessageBox.critical(self, "Substituição de imagens", detail)

    def _latest_products_file(self, directory: Path, collection_prefix: str = "") -> Path | None:
        pattern = (
            f"{collection_prefix}_produtos_com_imagens_*.json"
            if collection_prefix
            else "*_produtos_com_imagens_*.json"
        )
        files = sorted(
            directory.glob(pattern),
            key=lambda path: path.stat().st_mtime,
            reverse=True,
        )
        if self._is_precoce():
            v1 = self._is_priced_catalog()
            files = [path for path in files if ("_produtos_com_imagens_v1_" in path.name) == v1]
            if v1 and directory == self.active_pending_dir:
                reports = sorted(directory.glob(f"{collection_prefix}_v1_revisao_*.json"), key=lambda path: path.stat().st_mtime, reverse=True)
                if reports:
                    try:
                        report = json.loads(reports[0].read_text(encoding="utf-8"))
                        if not report.get("produtos_prontos") and (not files or reports[0].stat().st_mtime >= files[0].stat().st_mtime):
                            return None
                    except (OSError, ValueError):
                        return None
        return files[0] if files else None

    def _read_product_file(self, product_file: Path) -> list[dict]:
        payload = json.loads(product_file.read_text(encoding="utf-8"))
        if not isinstance(payload, list):
            raise ValueError("o JSON deve conter uma lista de produtos")
        return [product for product in payload if isinstance(product, dict)]

    def _archive_pending_root_files(self, keep_file: Path) -> int:
        if not self.active_pending_dir or not self.active_history_dir:
            return 0
        collection_prefix = self._active_collection_prefix()
        archived_count = 0
        for file_path in self.active_pending_dir.iterdir():
            if not file_path.is_file() or file_path == keep_file:
                continue
            if collection_prefix and not file_path.name.startswith(collection_prefix):
                continue
            self._move_file_to_dir(file_path, self.active_history_dir)
            archived_count += 1
        return archived_count

    def _move_file_to_dir(self, source: Path, destination_dir: Path) -> Path:
        destination_dir.mkdir(parents=True, exist_ok=True)
        destination = destination_dir / source.name
        sequence = 1
        while destination.exists():
            destination = destination_dir / f"{source.stem}_{sequence}{source.suffix}"
            sequence += 1
        return Path(shutil.move(str(source), str(destination)))

    def refresh_collections(self) -> None:
        if not self.token:
            self._show_login()
            return
        if not self.active_brand_key:
            return
        try:
            collections = fetch_collections_api(self.token, self.active_brand_key)
        except ApiError as exc:
            if self._handle_expired_session(exc):
                return
            QMessageBox.warning(self, "Colecoes", str(exc))
            return
        self.collections_by_brand[self._normalized_brand_key(self.active_brand_key)] = collections
        if self.active_brand_dir:
            for collection in collections:
                self._collection_directory(self.active_brand_dir, collection).mkdir(parents=True, exist_ok=True)
        self.suppress_empty_collection_message = True
        try:
            self._populate_active_collections(collections)
        finally:
            self.suppress_empty_collection_message = False
        self._show_brand_workspace_message(collections, "Colecoes atualizadas pela API.")
        self._show_active_empty_collection_message()

    def _populate_active_collections(self, collections: list[dict]) -> None:
        previous_slug = ""
        previous_context = self._active_collection_context()
        if previous_context:
            previous_slug = str(previous_context["data"].get("slug") or "")

        self.collection_contexts.clear()
        self.collections_list.clear()
        self.active_collection = None
        self.price_pdf_combo.clear()
        self.catalog_pdf_combo.clear()
        self.pdfs_list.clear()
        self.site_products_list.clear()
        if not self.active_brand_dir:
            return

        selected_row = 0
        for collection in sorted(
            collections,
            key=lambda item: (
                str(item.get("year") or ""),
                str(item.get("name") or item.get("slug") or "").lower(),
            ),
        ):
            directory_name = self._collection_directory_name(collection)
            if not directory_name:
                continue
            collection_dir = self.active_brand_dir / directory_name
            collection_dir.mkdir(parents=True, exist_ok=True)

            label = self._collection_label(collection)
            original_label = label
            sequence = 2
            while label in self.collection_contexts:
                label = f"{original_label} ({sequence})"
                sequence += 1
            self.collection_contexts[label] = {
                "data": dict(collection),
                "path": collection_dir,
                "directory_name": directory_name,
            }
            self.collections_list.addItem(QListWidgetItem(label))
            if previous_slug and str(collection.get("slug") or "") == previous_slug:
                selected_row = self.collections_list.count() - 1

        if self.collections_list.count():
            self.collections_list.setCurrentRow(selected_row)
        else:
            self.collection_api_info_label.setText("Nenhuma colecao cadastrada na API para esta marca.")
            self.site_products_status.setText("Nenhuma colecao selecionada.")
            self._refresh_upload_files()

    def _active_collection_context(self) -> dict | None:
        current = self.collections_list.currentItem()
        if not current:
            return None
        return self.collection_contexts.get(current.text())

    def _active_collection_prefix(self) -> str:
        context = self._active_collection_context()
        return str(context.get("directory_name") or "") if context else ""

    def _collection_changed(self, current: QListWidgetItem | None, _previous: QListWidgetItem | None) -> None:
        self.price_pdf_combo.clear()
        self.catalog_pdf_combo.clear()
        self.pdfs_list.clear()
        self.site_products_list.clear()
        if not current:
            self.active_collection = None
            self.collection_api_info_label.setText("")
            self.site_products_status.setText("Selecione uma colecao.")
            return

        context = self.collection_contexts.get(current.text())
        if not context:
            return
        self.active_collection = context["data"]
        collection_dir = context["path"]
        entries = sorted(collection_dir.iterdir(), key=lambda path: (not path.is_dir(), path.name.lower()))
        pdfs = [path for path in entries if path.is_file() and path.suffix.lower() == ".pdf"]
        for entry in entries:
            suffix = " [pasta]" if entry.is_dir() else ""
            self.pdfs_list.addItem(f"{entry.name}{suffix}")
        for pdf in pdfs:
            self.price_pdf_combo.addItem(pdf.name, pdf)
            self.catalog_pdf_combo.addItem(pdf.name, pdf)

        collection = context["data"]
        spread = collection.get("spread_default_percent")
        credit = collection.get("credit_colore_max_amount")
        display_start = str(collection.get("display_start_at") or "-")
        display_end = str(collection.get("display_end_at") or "-")
        coupons = collection.get("coupons") or []
        coupon_labels = [
            f"{coupon.get('code')} (-{coupon.get('spread_reduction_percent')}%)"
            for coupon in coupons
            if isinstance(coupon, dict) and coupon.get("code")
        ]
        if not coupon_labels and collection.get("coupon_code"):
            coupon_labels.append(
                f"{collection.get('coupon_code')} "
                f"(-{collection.get('coupon_spread_reduction_percent') or 0}%)"
            )
        coupon_summary = ", ".join(coupon_labels) if coupon_labels else "nenhum"
        self.collection_api_info_label.setText(
            "Dados atuais da API - "
            f"slug: {collection.get('slug') or '-'} | ano: {collection.get('year') or '-'} | "
            f"spread padrao: {spread if spread is not None else '-'}% | "
            f"credito Colore maximo: {credit if credit is not None else '-'} | "
            f"cupons: {coupon_summary} | exibicao: {display_start} ate {display_end}\n"
            f"Pasta local: {collection_dir}"
        )
        self._select_default_pdfs()
        self._refresh_page_counts()
        self._refresh_upload_files()
        self.refresh_site_products()
        self._log(f"Colecao selecionada: {current.text()} ({len(pdfs)} PDF(s)).")
        if not entries and not self.suppress_empty_collection_message:
            self._show_active_empty_collection_message()

    def _select_default_pdfs(self) -> None:
        price_index = -1
        for idx in range(self.price_pdf_combo.count()):
            name = self.price_pdf_combo.itemText(idx).lower()
            if "tabela" in name or "preco" in name or "preço" in name:
                price_index = idx
                self.price_pdf_combo.setCurrentIndex(idx)
                break

        catalog_index = -1
        for idx in range(self.catalog_pdf_combo.count()):
            name = self.catalog_pdf_combo.itemText(idx).lower()
            if "catalogo" in name or "catálogo" in name:
                catalog_index = idx
                self.catalog_pdf_combo.setCurrentIndex(idx)
                break
        if catalog_index < 0 and self.catalog_pdf_combo.count() > 1:
            for idx in range(self.catalog_pdf_combo.count()):
                if idx != price_index:
                    self.catalog_pdf_combo.setCurrentIndex(idx)
                    break

    def refresh_site_products(self) -> None:
        context = self._active_collection_context()
        if not context or not self.token:
            self.site_products_list.clear()
            self.site_products_status.setText("Selecione uma colecao.")
            return

        collection = context["data"]
        year = str(collection.get("year") or "").strip()
        slug = str(collection.get("slug") or collection.get("name") or "").strip()
        self.site_products_status.setText("Carregando produtos da API...")
        QApplication.processEvents()
        try:
            products = fetch_products_api(self.token, self.active_brand_key, year, slug)
        except ApiError as exc:
            self.site_products_list.clear()
            if self._handle_expired_session(exc):
                return
            self.site_products_status.setText(f"Nao foi possivel carregar os produtos: {exc}")
            return

        self.site_products_list.clear()
        for product in sorted(
            products,
            key=lambda item: str(item.get("produto_id") or item.get("id") or ""),
        ):
            product_id = str(product.get("produto_id") or product.get("id") or "-")
            description = str(product.get("description") or product.get("name") or "Sem descricao")
            cost = float(product.get("cost_price") or 0)
            final_price = float(product.get("price") or 0)
            active = "ativo" if product.get("is_active", True) else "inativo"
            self.site_products_list.addItem(
                f"{product_id} | {description} | custo: R$ {cost:.2f} | "
                f"venda: R$ {final_price:.2f} | {active}"
            )
        self.site_products_status.setText(
            f"{len(products)} produto(s) retornado(s) pelo backend para esta marca e colecao."
        )

    def _show_brand_workspace_message(self, collections: list[dict], heading: str = "") -> None:
        if not self.active_brand_dir:
            return
        if not heading:
            heading = "Pastas da marca e das colecoes sincronizadas com sucesso."
        lines = []
        for collection in collections:
            collection_dir = self._collection_directory(self.active_brand_dir, collection)
            lines.append(f"- {self._collection_label(collection)}: {collection_dir}")
        collection_summary = "\n".join(lines) if lines else "- nenhuma colecao cadastrada na API"
        QMessageBox.information(
            self,
            self.active_brand_label,
            (
                f"{heading}\n\nPasta da marca:\n{self.active_brand_dir}\n\n"
                f"Pastas das colecoes cadastradas no site:\n{collection_summary}\n\n"
                + self._input_files_help() + "\n\n"
                "Marcas, colecoes, configuracoes de preco e produtos sao consultados no backend."
            ),
        )

    def _show_active_empty_collection_message(self) -> None:
        context = self._active_collection_context()
        if not context:
            return
        collection_dir = context["path"]
        if any(collection_dir.iterdir()):
            return
        QMessageBox.information(
            self,
            "Colecao vazia",
            (
                f"Esta colecao esta vazia.\n{self._input_files_help()}\n\nPasta:\n{collection_dir}"
            ),
        )

    def _input_files_help(self) -> str:
        if self._is_precoce():
            return (
                "Escolha o modelo de cadastramento na tela da Precoce.\n"
                "default: adicione a tabela de precos e produtos e o PDF das imagens.\n"
                "V1: adicione somente o PDF com imagens, codigos, grade, descricao e precos.\n"
                "Depois clique em Atualizar colecoes da API para reler os arquivos."
            )
        return "Em cada pasta de colecao, adicione o PDF da tabela de valores e o PDF do catalogo com as imagens."

    def _refresh_page_counts(self) -> None:
        self._set_page_info(self.price_pdf_combo, self.price_pages_label, self.price_start, self.price_end)
        self._set_page_info(self.catalog_pdf_combo, self.catalog_pages_label, self.catalog_start, self.catalog_end)
        self._sync_v1_pdf()

    def _set_page_info(self, combo: QComboBox, label: QLabel, start: QSpinBox, end: QSpinBox) -> None:
        pdf_path = combo.currentData()
        if not pdf_path:
            label.setText("-")
            return
        try:
            pages = count_pdf_pages(pdf_path)
            label.setText(f"{pages} pagina(s)")
            start.setMaximum(max(1, pages))
            end.setMaximum(max(1, pages))
            if end.value() == 1 or end.value() > pages:
                end.setValue(pages)
        except Exception as exc:
            label.setText(f"Erro ao contar paginas: {exc}")

    def process_price_table(self) -> None:
        selection = self._get_price_selection()
        if not selection:
            return
        current, pdf_path, start_page, end_page = selection
        context = self._active_collection_context()
        if not context or not self.active_pending_dir:
            return

        self._set_price_buttons_enabled(False)
        self._log(f"Processando tabela: {Path(pdf_path).name}, paginas {start_page}-{end_page}.")

        self.thread = QThread()
        self.worker = PriceProcessWorker(
            pdf_path=Path(pdf_path),
            output_dir=self.active_pending_dir,
            collection=context["directory_name"],
            start_page=start_page,
            end_page=end_page,
        )
        self.worker.moveToThread(self.thread)
        self.thread.started.connect(self.worker.run)
        self.worker.finished.connect(self._price_process_finished)
        self.worker.failed.connect(self._price_process_failed)
        self.worker.finished.connect(self.thread.quit)
        self.worker.failed.connect(self.thread.quit)
        self.thread.finished.connect(self.worker.deleteLater)
        self.thread.finished.connect(self.thread.deleteLater)
        self.thread.finished.connect(self._thread_finished)
        self.thread.start()

    def validate_price_table(self) -> None:
        selection = self._get_price_selection()
        if not selection:
            return
        current, pdf_path, start_page, end_page = selection
        context = self._active_collection_context()
        if not context or not self.active_pending_dir:
            return

        self._set_price_buttons_enabled(False)
        self._log(f"Validando tabela: {Path(pdf_path).name}, paginas {start_page}-{end_page}.")

        self.thread = QThread()
        self.worker = PriceValidationWorker(
            pdf_path=Path(pdf_path),
            output_dir=self.active_pending_dir,
            collection=context["directory_name"],
            start_page=start_page,
            end_page=end_page,
        )
        self.worker.moveToThread(self.thread)
        self.thread.started.connect(self.worker.run)
        self.worker.finished.connect(self._price_validation_finished)
        self.worker.failed.connect(self._price_validation_failed)
        self.worker.finished.connect(self.thread.quit)
        self.worker.failed.connect(self.thread.quit)
        self.thread.finished.connect(self.worker.deleteLater)
        self.thread.finished.connect(self.thread.deleteLater)
        self.thread.finished.connect(self._thread_finished)
        self.thread.start()

    def search_catalog_images(self) -> None:
        current = self.collections_list.currentItem()
        catalog_pdf_path = self.catalog_pdf_combo.currentData()
        context = self._active_collection_context()
        if (
            not current
            or not context
            or not catalog_pdf_path
            or not self.active_pending_dir
            or not self.active_colors_dir
        ):
            QMessageBox.warning(self, "Dados incompletos", "Selecione a colecao e o PDF do catalogo de produtos.")
            return

        start_page = self.catalog_start.value()
        end_page = self.catalog_end.value()
        if end_page < start_page:
            QMessageBox.warning(self, "Paginas invalidas", "A pagina final do catalogo deve ser maior ou igual a inicial.")
            return

        price_json_path = find_latest_price_json(self.active_pending_dir, context["directory_name"])
        if not price_json_path:
            QMessageBox.warning(
                self,
                "Tabela de valores obrigatoria",
                "Antes de buscar imagens, gere o JSON usando o botao 'Processar tabela de valores'.",
            )
            return

        self._set_price_buttons_enabled(False)
        self._log(f"Buscando imagens no catalogo: {Path(catalog_pdf_path).name}, paginas {start_page}-{end_page}.")
        self._log(f"JSON de tabela usado: {price_json_path}")

        self.thread = QThread()
        self.worker = CatalogImageWorker(
            catalog_pdf_path=Path(catalog_pdf_path),
            price_json_path=price_json_path,
            output_dir=self.active_pending_dir,
            colors_dir=self.active_colors_dir,
            collection=context["directory_name"],
            start_page=start_page,
            end_page=end_page,
        )
        self.worker.moveToThread(self.thread)
        self.thread.started.connect(self.worker.run)
        self.worker.finished.connect(self._catalog_image_finished)
        self.worker.failed.connect(self._catalog_image_failed)
        self.worker.finished.connect(self.thread.quit)
        self.worker.failed.connect(self.thread.quit)
        self.thread.finished.connect(self.worker.deleteLater)
        self.thread.finished.connect(self.thread.deleteLater)
        self.thread.finished.connect(self._thread_finished)
        self.thread.start()

    def _get_price_selection(self) -> tuple[QListWidgetItem, Path, int, int] | None:
        current = self.collections_list.currentItem()
        pdf_path = self.price_pdf_combo.currentData()
        if not current or not pdf_path:
            QMessageBox.warning(self, "Dados incompletos", "Selecione a colecao e o PDF da tabela de valores.")
            return None
        start_page = self.price_start.value()
        end_page = self.price_end.value()
        if end_page < start_page:
            QMessageBox.warning(self, "Paginas invalidas", "A pagina final da tabela deve ser maior ou igual a inicial.")
            return None
        return current, Path(pdf_path), start_page, end_page

    @Slot(object)
    def _price_process_finished(self, result: object) -> None:
        self._log(f"Produtos extraidos: {len(result.records)}")
        self._log(f"JSON salvo em: {result.json_path}")
        self._log(f"Excel salvo em: {result.excel_path}")
        self._log("Use 'Validar tabela de valores' para gerar a planilha de conferencia.")
        QMessageBox.information(self, "Processamento concluido", f"{len(result.records)} registros extraidos.")

    @Slot(str)
    def _price_process_failed(self, detail: str) -> None:
        self._log("Falha no processamento.")
        self._log(detail)
        QMessageBox.critical(self, "Erro ao processar", detail.splitlines()[0] if detail else "Erro desconhecido.")

    @Slot(object)
    def _price_validation_finished(self, result: object) -> None:
        ok_count = len(result.rows) - len(result.issues)
        self._log(f"Linhas conferidas: {len(result.rows)}")
        self._log(f"Linhas OK: {ok_count}")
        self._log(f"Linhas para revisar: {len(result.issues)}")
        self._log(f"Relatorio JSON: {result.json_path}")
        self._log(f"Relatorio Excel: {result.excel_path}")

        if result.issues:
            QMessageBox.warning(
                self,
                "Validacao concluida",
                f"{len(result.issues)} linha(s) precisam de revisao. Abra a aba 'revisar' no Excel gerado.",
            )
        else:
            QMessageBox.information(self, "Validacao concluida", "Nenhuma divergencia encontrada.")

    @Slot(str)
    def _price_validation_failed(self, detail: str) -> None:
        self._log("Falha na validacao.")
        self._log(detail)
        QMessageBox.critical(self, "Erro ao validar", detail.splitlines()[0] if detail else "Erro desconhecido.")

    @Slot(object)
    def _catalog_image_finished(self, result: object) -> None:
        try:
            archived_count = self._archive_pending_root_files(result.output_json_path)
        except OSError as exc:
            archived_count = 0
            self._log(f"Nao foi possivel mover arquivos antigos para historico: {exc}")

        self._log(f"Produtos no JSON: {result.products_count}")
        self._log(f"Imagens salvas: {result.images_count}")
        self._log(f"Produtos sem imagem: {result.products_without_images}")
        self._log(f"Cores encontradas no catalogo: {result.colors_found_count}")
        self._log(f"Cores novas cadastradas: {result.new_colors_count}")
        self._log(f"Pasta de imagens: {result.image_dir}")
        self._log(f"JSON com imagens: {result.output_json_path}")
        self._log(f"Arquivos antigos movidos para historico: {archived_count}")
        self._log(f"JSON de cores: {result.colors_json_path}")
        self._refresh_upload_files()
        QMessageBox.information(
            self,
            "Busca concluida",
            f"{result.images_count} imagem(ns) salva(s). {result.products_without_images} produto(s) ficaram sem imagem.",
        )

    @Slot(str)
    def _catalog_image_failed(self, detail: str) -> None:
        self._log("Falha ao buscar imagens.")
        self._log(detail)
        QMessageBox.critical(self, "Erro ao buscar imagens", detail.splitlines()[0] if detail else "Erro desconhecido.")

    def _thread_finished(self) -> None:
        self.thread = None
        self.worker = None
        self._set_price_buttons_enabled(True)
        if self._is_priced_catalog():
            self.statusBar().showMessage(self.v1_panel.status.text(), 10000)

    def _set_price_buttons_enabled(self, enabled: bool) -> None:
        self.process_price_btn.setEnabled(enabled)
        self.validate_price_btn.setEnabled(enabled)
        self.catalog_btn.setEnabled(enabled)
        self.collections_list.setEnabled(enabled)
        self.priced_catalog_btn.setEnabled(enabled)
        self.model_combo.setEnabled(enabled)
        self.price_pdf_combo.setEnabled(enabled)
        self.catalog_pdf_combo.setEnabled(enabled)
        self.brand_page.setEnabled(enabled or self._is_priced_catalog())
        self.brand_back_btn.setEnabled(enabled)
        self.refresh_collections_btn.setEnabled(enabled)
        self.v1_panel.set_busy(not enabled)
        self._set_upload_buttons_enabled(enabled)

    def _set_upload_buttons_enabled(self, enabled: bool) -> None:
        self.site_upload_mode.setEnabled(enabled and not self._using_image_only_source())
        self.remove_prices_check.setEnabled(enabled)
        self.v1_panel.remove_prices_check.setEnabled(enabled)
        self.preview_clean_images_btn.setEnabled(enabled and self.remove_prices_check.isChecked() and self._prepared_image_product_file() is not None)
        self.upload_products_btn.setEnabled(enabled)
        self.upload_images_btn.setEnabled(enabled)
        if enabled and (self._is_priced_catalog() or self._is_replacing_images()):
            self._refresh_upload_files()

    def _log(self, message: str) -> None:
        self.log.append(message)
        self.v1_panel.details.append(message)

    def closeEvent(self, event) -> None:
        if self.thread is not None and self.thread.isRunning():
            QMessageBox.information(self, "Processamento em andamento", "Aguarde o processamento terminar antes de fechar o cadastrador.")
            event.ignore()
            return
        super().closeEvent(event)


def main() -> int:
    app = QApplication(sys.argv)
    app.setStyleSheet(
        """
        QWidget { font-size: 14px; }
        QLabel#Title { font-size: 26px; font-weight: 700; }
        QLabel#Subtitle { color: #555; margin-bottom: 14px; }
        QPushButton { min-height: 34px; padding: 6px 12px; }
        QPushButton#BrandButton { font-size: 22px; font-weight: 700; }
        QGroupBox { font-weight: 700; margin-top: 12px; }
        QGroupBox::title { subcontrol-origin: margin; left: 8px; padding: 0 4px; }
        QTextEdit { font-family: Consolas, monospace; }
        """
    )
    window = MainWindow()
    window.show()
    return app.exec()


if __name__ == "__main__":
    raise SystemExit(main())
