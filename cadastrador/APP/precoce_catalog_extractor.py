"""Precoce V1: extract independent product cards from a single priced catalog.

Native PDF text is preferred. Raster cards use local Tesseract OCR; uncertain
or conflicting records go to a separate review report, never to the import file.
"""
from __future__ import annotations

import json
import io
import hashlib
import os
import re
import shutil
import uuid
from dataclasses import dataclass
from datetime import datetime
from pathlib import Path
from statistics import median
from typing import Any, Callable

from price_extractor import ExtractionError, normalize_text, parse_price, parse_size_range


GRADE_RE = re.compile(r"\b(?:GRADE|TAMANHOS?)\b\s*[:\-]?\s*(.*)", re.I)
MONEY_RE = re.compile(r"R\s*\$\s*(\d{1,3}(?:\.\d{3})*,\d{2})\b", re.I)
SECONDARY_RE = re.compile(r"^[A-Za-z0-9]+(?:\.[A-Za-z0-9]+){2,}$")


@dataclass(frozen=True)
class PricedCatalogResult:
    records: list[dict[str, Any]]
    output_json_path: Path | None
    report_json_path: Path
    excel_path: Path
    image_dir: Path
    review_count: int
    ignored_pages: list[int]
    warnings: list[str]
    mode: str = "both"
    data_json_path: Path | None = None
    session_path: Path | None = None


def _pdf_identity(path: Path) -> dict:
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(block)
    stat = path.stat()
    return {"path": str(path.resolve()), "size": stat.st_size, "mtime_ns": stat.st_mtime_ns, "sha256": digest.hexdigest()}


def _lines(words: list[dict]) -> list[dict]:
    """Group words by visual baseline, without merging adjacent card columns."""
    groups: list[list[dict]] = []
    for word in sorted(words, key=lambda w: (w["top"], w["x0"])):
        if not groups or abs(word["top"] - groups[-1][0]["top"]) > max(2, (word["bottom"] - word["top"]) * .45):
            groups.append([word])
        else:
            groups[-1].append(word)
    return [
        {
            "text": normalize_text(" ".join(w["text"] for w in sorted(group, key=lambda w: w["x0"]))),
            "bottom": max(w["bottom"] for w in group),
            "confidence": min(w.get("confidence", 100) for w in group),
            "words": sorted(group, key=lambda w: w["x0"]),
        }
        for group in groups
    ]


def _strip_label(text: str, label: str) -> str:
    return re.sub(rf"^{label}\s*[:\-]?\s*", "", text, flags=re.I).strip()


def parse_card(lines: list[dict], page: int, position: int, collection: str) -> dict | None:
    texts = [line["text"] for line in lines]
    grade_indexes = [i for i, text in enumerate(texts) if GRADE_RE.search(text)]
    prices = [(i, MONEY_RE.search(text)) for i, text in enumerate(texts) if MONEY_RE.search(text)]
    secondary_indexes = [i for i, text in enumerate(texts) if SECONDARY_RE.fullmatch(_strip_label(text, r"C[ÓO]DIGO\s*B"))]
    if not grade_indexes and not secondary_indexes:
        return None  # Illustration, cover, index or other non-product content.

    issues = []
    grade_index = grade_indexes[0] if grade_indexes else None
    secondary_index = secondary_indexes[0] if secondary_indexes else (grade_index - 1 if grade_index is not None and grade_index >= 1 else None)
    code_index = secondary_index - 1 if secondary_index is not None and secondary_index >= 1 else None
    codigo = _strip_label(texts[code_index], r"C[ÓO]DIGO") if code_index is not None else None
    codigo_b = _strip_label(texts[secondary_index], r"C[ÓO]DIGO\s*B") if secondary_index is not None else None
    tamanho = texts[grade_index] if grade_index is not None else None
    price_index, match = prices[0] if prices else (None, None)
    price = parse_price(match.group(1)) if match else None
    description_lines = texts[grade_index + 1:price_index] if grade_index is not None else []
    description_lines = [_strip_label(text, r"DESCRI[ÇC][ÃA]O") for text in description_lines]
    composition_lines = [text for text in description_lines if re.search(r"\d+\s*%", text)]
    size_value = GRADE_RE.search(tamanho).group(1) if tamanho else ""
    size_value = re.sub(r"\s+(?:AO|AT[ÉE])\s+", " a ", size_value, flags=re.I)
    size_value = re.sub(r"\s+A\s+", " a ", size_value, flags=re.I)
    if not codigo or not re.search(r"\d", codigo) or not re.fullmatch(r"[\w .\-/]+", codigo):
        issues.append("Codigo principal ausente ou invalido")
    if not codigo_b or not re.search(r"\d", codigo_b) or not re.fullmatch(r"[\w .\-/]+", codigo_b):
        issues.append("Codigo B ausente ou ilegivel")
    valid_sizes = re.fullmatch(r"(?:RN|PR|P|M|G|GG|\d{1,2})(?:\s+a\s+(?:RN|PR|P|M|G|GG|\d{1,2}))?|[ÚU]NICO", size_value, re.I)
    if not valid_sizes:
        issues.append("Grade ausente ou nao reconhecida")
    if not description_lines:
        issues.append("Descricao ausente")
    if price is None or price <= 0:
        issues.append("Preco de custo ausente ou invalido")
    if len(grade_indexes) > 1 or len(prices) > 1 or len(secondary_indexes) > 1:
        issues.append("Mais de um produto na mesma regiao; revisar separacao")
    critical_indexes = [i for i in (code_index, secondary_index, grade_index, price_index) if i is not None]
    if any(lines[i].get("confidence", 100) < 75 for i in critical_indexes):
        issues.append("OCR com baixa confianca nos codigos, tamanho ou preco")
    if grade_index is not None and price_index is not None and any(line.get("confidence", 100) < 75 for line in lines[grade_index + 1:price_index]):
        issues.append("OCR com baixa confianca na descricao ou composicao")
    if any(line.get("ocr_conflict") for line in lines):
        issues.append("Leituras OCR divergentes; conferir codigos e preco")
    inicio, fim, sizes = parse_size_range(size_value.upper().replace(" A ", " a ")) if valid_sizes else (None, None, [])
    return {
        "pagina": page, "posicao": position, "codigo": codigo, "codigo_b": codigo_b,
        "produto_id": codigo, "nome_tabela": collection, "tamanho": tamanho,
        "tamanho_original": size_value, "tamanho_inicio": inicio, "tamanho_fim": fim,
        "tamanhos_array": sizes, "size": [str(size) for size in sizes],
        "descricao": normalize_text(" ".join(description_lines)) or None,
        "composicao": normalize_text(" ".join(composition_lines)) or None,
        "preco_custo": float(price) if price is not None else None, "moeda": "BRL",
        "cores": [], "revisar": issues,
        "_header_bottom": lines[price_index]["bottom"] if price_index is not None else None,
    }


def _white_splits(image: Any, axis: int) -> list[int]:
    """Find internal white gutters; never assume a fixed four-card grid."""
    from PIL import Image

    width, height = image.size
    small = image.convert("RGB").resize((min(width, 700), min(height, 1000)), Image.Resampling.BILINEAR)
    pixels = small.load()
    length, cross = (small.width, small.height) if axis == 0 else (small.height, small.width)
    white = []
    for index in range(length):
        count = sum(min(pixels[index, c] if axis == 0 else pixels[c, index]) > 235 for c in range(cross))
        white.append(count / cross > .975)
    runs = []
    start = None
    for index, is_white in enumerate(white + [False]):
        if is_white and start is None:
            start = index
        elif not is_white and start is not None:
            if index - start >= 2 and start > length * .08 and index < length * .92:
                runs.append(round(((start + index) / 2) * (width if axis == 0 else height) / length))
            start = None
    return runs


def _sort_card_boxes(boxes):
    """Align near-equal tops into rows before sorting from left to right."""
    if not boxes:
        return []
    tolerance = max(3, median(box[3]-box[1] for box in boxes) * .08)
    rows = []
    for box in sorted(boxes, key=lambda b: b[1]):
        if not rows or box[1] - rows[-1][0][1] > tolerance:
            rows.append([box])
        else:
            rows[-1].append(box)
    return [box for row in rows for box in sorted(row, key=lambda b: b[0])]


def card_boxes(page: Any, image: Any) -> list[tuple[float, float, float, float]]:
    native = []
    for item in page.images:
        box = (max(0, item["x0"]), max(0, item["top"]), min(page.width, item["x1"]), min(page.height, item["bottom"]))
        if (box[2] - box[0]) * (box[3] - box[1]) > page.width * page.height * .06 and box not in native:
            native.append(box)
    # A full-page scan must be segmented using its visible gutters.
    overlaps = any(
        min(a[2], b[2]) > max(a[0], b[0]) + 2 and min(a[3], b[3]) > max(a[1], b[1]) + 2
        for i, a in enumerate(native) for b in native[i + 1:]
    )
    if native and not overlaps and all((b[2]-b[0]) * (b[3]-b[1]) < page.width * page.height * .85 for b in native):
        return _sort_card_boxes(native)

    def split(box: tuple[int, int, int, int], depth: int = 0) -> list[tuple]:
        crop = image.crop(box)
        if depth >= 6:
            return [box]
        for axis in (1, 0):
            cuts = _white_splits(crop, axis)
            extent = crop.width if axis == 0 else crop.height
            bounds = [0] + cuts + [extent]
            if cuts and all(b - a > extent * .13 for a, b in zip(bounds, bounds[1:])):
                result = []
                for a, b in zip(bounds, bounds[1:]):
                    child = (box[0] + a, box[1], box[0] + b, box[3]) if axis == 0 else (box[0], box[1] + a, box[2], box[1] + b)
                    result.extend(split(child, depth + 1))
                return result
        return [box]

    scale_x, scale_y = page.width / image.width, page.height / image.height
    boxes = [(x0*scale_x, y0*scale_y, x1*scale_x, y1*scale_y) for x0, y0, x1, y1 in split((0, 0, image.width, image.height))]
    return _sort_card_boxes(boxes)


def _configure_ocr() -> Any:
    import pytesseract

    configured = os.environ.get("TESSERACT_CMD")
    if configured:
        pytesseract.pytesseract.tesseract_cmd = configured
    elif not shutil.which(pytesseract.pytesseract.tesseract_cmd):
        for root in (os.environ.get("ProgramFiles", r"C:\Program Files"), os.environ.get("ProgramFiles(x86)", r"C:\Program Files (x86)")):
            candidate = Path(root) / "Tesseract-OCR" / "tesseract.exe"
            if candidate.is_file():
                pytesseract.pytesseract.tesseract_cmd = str(candidate)
                break
    return pytesseract


def ocr_lines(image: Any, width: float, height: float) -> list[dict]:
    from PIL import Image, ImageOps

    engine = _configure_ocr()
    languages = engine.get_languages(config="")
    lang = "+".join(language for language in ("por", "eng") if language in languages)
    if not lang:
        raise ExtractionError("Instale os idiomas por ou eng no Tesseract OCR.")
    # Small white lettering needs a larger raster. Both polarities are handled
    # by Tesseract; autocontrast helps low-contrast catalog backgrounds.
    factor = max(1, 1600 / image.width)
    raster = ImageOps.autocontrast(image.convert("RGB").resize((round(image.width * factor), round(image.height * factor)), Image.Resampling.LANCZOS))
    trials = []
    # Sparse text handles varying placement. A second pass isolates the usual
    # upper commercial header from faces and patterns which confuse OCR.
    header = (round(raster.width * .08), round(raster.height * .02), round(raster.width * .99), round(raster.height * .36))
    for crop_box, psm in (((0, 0, raster.width, raster.height), 11), (header, 6)):
        data = engine.image_to_data(raster.crop(crop_box), lang=lang, config=f"--psm {psm}", output_type=engine.Output.DICT)
        words = []
        for i, text in enumerate(data["text"]):
            if not text.strip():
                continue
            words.append({
                "text": text, "x0": (crop_box[0] + data["left"][i]) / raster.width * width,
                "top": (crop_box[1] + data["top"][i]) / raster.height * height,
                "bottom": (crop_box[1] + data["top"][i] + data["height"][i]) / raster.height * height,
                "confidence": float(data["conf"][i]),
            })
        lines = _lines(words)
        record = parse_card(lines, 1, 1, "OCR")
        if record is not None:
            trials.append((record, lines))
    if not trials:
        return []
    trials.sort(key=lambda trial: (len(trial[0]["revisar"]), -sum(line["confidence"] for line in trial[1]) / max(1, len(trial[1]))))
    selected, lines = trials[0]
    # Conflicting readings must never silently choose a different product ID.
    if any(
        other[field] is not None and selected[field] is not None and other[field].casefold() != selected[field].casefold()
        for other, _ in trials[1:] for field in ("codigo", "codigo_b")
    ) or any(other["preco_custo"] is not None and selected["preco_custo"] is not None and other["preco_custo"] != selected["preco_custo"] for other, _ in trials[1:]):
        lines[0]["ocr_conflict"] = True
    return lines


def _page_raster(page: Any) -> Any:
    from PIL import Image

    # Avoid interpolating already-small letters in a full-page JPEG scan.
    if len(page.images) == 1 and not page.rotation and not page.chars:
        item = page.images[0]
        if abs(item["x0"]) < 1 and abs(item["top"]) < 1 and abs(item["x1"]-page.width) < 1 and abs(item["bottom"]-page.height) < 1:
            try:
                with Image.open(io.BytesIO(item["stream"].get_data())) as original:
                    if abs(original.width / original.height - page.width / page.height) < .01:
                        return original.convert("RGB")
            except (OSError, ValueError):
                pass
    return page.to_image(resolution=180, antialias=True).original.convert("RGB")


def _public_record(record: dict) -> dict:
    return {key: value for key, value in record.items() if not key.startswith("_")}


def process_priced_catalog(
    pdf_path: str | Path, output_dir: str | Path, collection_name: str,
    start_page: int | None = None, end_page: int | None = None,
    *, mode: str = "both", session_path: str | Path | None = None,
    progress: Callable[[str], None] | None = None,
) -> PricedCatalogResult:
    import pdfplumber

    path, out = Path(pdf_path), Path(output_dir)
    if not path.is_file():
        raise ExtractionError(f"PDF nao encontrado: {path}")
    if mode not in ("products", "images", "both"):
        raise ExtractionError("Modo de leitura invalido.")
    if mode == "images":
        if session_path is None:
            raise ExtractionError("Leia os produtos deste PDF antes de extrair somente as imagens.")
        return _extract_session_images(path, out, collection_name, Path(session_path), start_page, end_page, progress)
    out.mkdir(parents=True, exist_ok=True)
    image_dir = out / "IMAGEMS"
    image_dir.mkdir(exist_ok=True)
    stamp = datetime.now().strftime("%Y%m%d_%H%M%S_%f")
    prefix = re.sub(r"[^A-Za-z0-9_-]+", "_", collection_name).strip("_")
    candidates, review, ignored, warnings = [], [], [], []
    identity = _pdf_identity(path)
    with pdfplumber.open(path) as pdf:
        start = 1 if start_page is None else start_page
        end = len(pdf.pages) if end_page is None else end_page
        if start < 1 or end < start or end > len(pdf.pages):
            raise ExtractionError("Intervalo de paginas invalido.")
        for page_number in range(start, end + 1):
            if progress:
                progress(f"Lendo produtos · página {page_number} de {end}")
            page = pdf.pages[page_number - 1]
            raster = _page_raster(page)
            words = page.extract_words() or []
            found = 0
            unparsed = []
            for position, box in enumerate(card_boxes(page, raster), 1):
                ocr_failed = False
                x0, top, x1, bottom = box
                native_words = [dict(w, top=w["top"] - top, bottom=w["bottom"] - top) for w in words if x0 <= (w["x0"] + w["x1"]) / 2 <= x1 and top <= (w["top"] + w["bottom"]) / 2 <= bottom]
                record = parse_card(_lines(native_words), page_number, position, collection_name)
                if record is not None:
                    record["fonte_extracao"] = "texto_pdf"
                pixel_box = (round(x0/page.width*raster.width), round(top/page.height*raster.height), round(x1/page.width*raster.width), round(bottom/page.height*raster.height))
                card = raster.crop(pixel_box)
                if record is None or record["revisar"]:
                    try:
                        ocr_record = parse_card(ocr_lines(card, x1-x0, bottom-top), page_number, position, collection_name)
                    except Exception as exc:
                        # An unreadable page must be visible in the report; it cannot
                        # silently disappear as if it were an illustration.
                        warning = f"Pagina {page_number}, regiao {position}: OCR indisponivel: {exc}"
                        warnings.append(warning)
                        if record is None:
                            review.append({"pagina": page_number, "posicao": position, "revisar": [warning]})
                            found += 1
                            ocr_failed = True
                        ocr_record = None
                    if ocr_record is not None and (record is None or len(ocr_record["revisar"]) < len(record["revisar"])):
                        record = ocr_record
                        record["fonte_extracao"] = "ocr"
                if record is None:
                    if not ocr_failed:
                        unparsed.append(position)
                    continue
                found += 1
                if record["revisar"]:
                    review.append(_public_record(record))
                    continue
                # Cache coordinates so photos can be extracted later without OCR.
                header_bottom = record.pop("_header_bottom")
                crop_top = round((header_bottom + 3) / (bottom - top) * card.height)
                if crop_top > card.height * .45:
                    record["revisar"].append("Bloco comercial fora do topo; revisar recorte da imagem")
                    review.append(_public_record(record))
                    continue
                record["_crop"] = {"pagina": page_number, "bbox": list(box), "photo_top": top + header_bottom + 3}
                candidates.append(record)
            if not found:
                ignored.append(page_number)
            else:
                for position in unparsed:
                    review.append({"pagina": page_number, "posicao": position, "revisar": ["Pagina com produtos: nenhum bloco comercial legivel nesta regiao; confira se e ilustrativa ou produto"]})

    # Deduplicate before writing any image or importable JSON. Conflicting prices
    # or grades for the same code are held back for manual review.
    groups: dict[str, list[dict]] = {}
    for record in candidates:
        groups.setdefault(re.sub(r"\s+", " ", record["codigo"]).casefold(), []).append(record)
    records, crops_by_uuid = [], {}
    for group in groups.values():
        signatures = {(r["codigo_b"], r["tamanho_original"], r["preco_custo"], r["descricao"]) for r in group}
        if len(signatures) > 1:
            for record in group:
                record["revisar"].append("Mesmo codigo com informacoes divergentes no catalogo")
                review.append(_public_record(record))
            continue
        record = group[0]
        record["Number"] = len(records) + 1
        record["UUID"] = str(uuid.uuid4())
        record["imagem"] = []
        crops_by_uuid[record["UUID"]] = [occurrence["_crop"] for occurrence in group]
        record.pop("revisar")
        records.append(_public_record(record))

    stat = path.stat()
    if (stat.st_size, stat.st_mtime_ns) != (identity["size"], identity["mtime_ns"]):
        raise ExtractionError("O PDF foi alterado durante a leitura. Leia os produtos novamente.")
    report_path = out / f"{prefix}_v1_revisao_{stamp}.json"
    report = {"modelo": "precoce_v1", "modo": "products", "pdf": str(path), "paginas_ignoradas": ignored, "avisos": warnings, "revisar": review, "produtos_lidos": len(records), "produtos_prontos": 0}
    report_path.write_text(json.dumps(report, ensure_ascii=False, indent=2), encoding="utf-8")
    excel_path = out / f"{prefix}_v1_conferencia_{stamp}.xlsx"
    _write_report_excel(excel_path, records, review, ignored, warnings)
    data_path = out / f"{prefix}_v1_dados_{stamp}.json"
    data_path.write_text(json.dumps(records, ensure_ascii=False, indent=2), encoding="utf-8")
    saved_session = out / f"{prefix}_v1_sessao_{stamp}.json"
    session = {
        "version": 1, "pdf": identity, "collection": collection_name,
        "start_page": start, "end_page": end, "records": records, "crops": crops_by_uuid,
        "report": report, "report_json_path": str(report_path.resolve()),
        "excel_path": str(excel_path.resolve()), "data_json_path": str(data_path.resolve()),
    }
    saved_session.write_text(json.dumps(session, ensure_ascii=False, indent=2), encoding="utf-8")
    if mode == "both" and records:
        result = _extract_session_images(path, out, collection_name, saved_session, start, end, progress)
        return PricedCatalogResult(result.records, result.output_json_path, result.report_json_path, result.excel_path, result.image_dir, result.review_count, result.ignored_pages, result.warnings, "both", data_path, saved_session)
    return PricedCatalogResult(records, None, report_path, excel_path, image_dir, len(review), ignored, warnings, mode, data_path, saved_session)


def _extract_session_images(path: Path, out: Path, collection: str, session_path: Path, start_page: int | None, end_page: int | None, progress: Callable[[str], None] | None) -> PricedCatalogResult:
    import pdfplumber

    session = json.loads(session_path.read_text(encoding="utf-8"))
    if session.get("version") != 1 or session.get("collection") != collection:
        raise ExtractionError("A leitura salva pertence a outra colecao. Leia os produtos novamente.")
    if session["pdf"]["sha256"] != _pdf_identity(path)["sha256"]:
        raise ExtractionError("O PDF foi alterado. Leia os produtos novamente antes das imagens.")
    if (start_page is not None and start_page != session["start_page"]) or (end_page is not None and end_page != session["end_page"]):
        raise ExtractionError("O intervalo de paginas mudou. Leia os produtos novamente.")
    records = session["records"]
    out.mkdir(parents=True, exist_ok=True)
    image_dir = out / "IMAGEMS"
    image_dir.mkdir(exist_ok=True)
    stamp = datetime.now().strftime("%Y%m%d_%H%M%S_%f")
    prefix = re.sub(r"[^A-Za-z0-9_-]+", "_", collection).strip("_")
    with pdfplumber.open(path) as pdf:
        last_page, raster = None, None
        for number, record in enumerate(records, 1):
            if progress:
                progress(f"Extraindo imagens · produto {number} de {len(records)} · {record['codigo']}")
            record["imagem"] = []
            for index, crop in enumerate(session["crops"][record["UUID"]], 1):
                page = pdf.pages[crop["pagina"] - 1]
                if last_page != crop["pagina"]:
                    raster = _page_raster(page)
                    last_page = crop["pagina"]
                x0, top, x1, bottom = crop["bbox"]
                photo_top = crop["photo_top"]
                if not (0 <= x0 < x1 <= page.width and 0 <= top < photo_top < bottom <= page.height):
                    raise ExtractionError("Recorte de imagem invalido. Leia os produtos novamente.")
                name = f"{record['UUID']}_{index}.jpg"
                box = (round(x0/page.width*raster.width), round(photo_top/page.height*raster.height), round(x1/page.width*raster.width), round(bottom/page.height*raster.height))
                raster.crop(box).save(image_dir / name, "JPEG", quality=92)
                record["imagem"].append(name)
    output_path = None
    if records:
        output_path = out / f"{prefix}_produtos_com_imagens_v1_{stamp}.json"
        output_path.write_text(json.dumps(records, ensure_ascii=False, indent=2), encoding="utf-8")
    report = session["report"]
    report.update(modo="images", produtos_prontos=len(records))
    report_path = out / f"{prefix}_v1_revisao_{stamp}.json"
    report_path.write_text(json.dumps(report, ensure_ascii=False, indent=2), encoding="utf-8")
    excel_path = out / f"{prefix}_v1_conferencia_{stamp}.xlsx"
    _write_report_excel(excel_path, records, report["revisar"], report["paginas_ignoradas"], report["avisos"])
    session.update(report=report, report_json_path=str(report_path.resolve()), excel_path=str(excel_path.resolve()), output_json_path=str(output_path.resolve()) if output_path else None)
    session_path.write_text(json.dumps(session, ensure_ascii=False, indent=2), encoding="utf-8")
    return PricedCatalogResult(records, output_path, report_path, excel_path, image_dir, len(report["revisar"]), report["paginas_ignoradas"], report["avisos"], "images", Path(session["data_json_path"]), session_path)


def _write_report_excel(path: Path, records: list[dict], review: list[dict], ignored: list[int], warnings: list[str]) -> None:
    import xlsxwriter

    with xlsxwriter.Workbook(str(path), {"strings_to_formulas": False, "strings_to_urls": False}) as workbook:
        for name, rows in (("produtos", records), ("revisar", review), ("paginas_ignoradas", [{"pagina": p} for p in ignored]), ("avisos", [{"aviso": w} for w in warnings])):
            sheet = workbook.add_worksheet(name)
            headers = list(dict.fromkeys(key for row in rows for key in row))
            for column, header in enumerate(headers):
                sheet.write(0, column, header)
            for number, row in enumerate(rows, 1):
                for column, key in enumerate(headers):
                    value = row.get(key)
                    sheet.write(number, column, json.dumps(value, ensure_ascii=False) if isinstance(value, (list, dict)) else value)
            sheet.freeze_panes(1, 0)
            sheet.set_column(0, max(0, len(headers) - 1), 22)
            if headers:
                sheet.autofilter(0, 0, len(rows), len(headers) - 1)
